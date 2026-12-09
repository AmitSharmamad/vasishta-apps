// Package store keeps the home in Postgres and publishes what happens in Kafka. A change is saved
// together with its records, and then they are published in order.
package store

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hearth/src/rules"
)

// publishesWithin is how long Kafka has to take what is new.
const publishesWithin = 10 * time.Second

// Store lets one change after another through.
type Store struct {
	// turn holds one token; who has it may look at and change the rest.
	turn   chan struct{}
	tables *pgxpool.Pool
	topics *topics
	data   []byte
	kept
	deliveries []Delivery
	// behind is set when Kafka may lack records.
	behind bool

	// saved is the home as it was last saved, for who only looks: a change is made on a copy, so a saved
	// home never changes. unsure is set when it is not known what Postgres has saved. Both need no turn.
	saved  atomic.Pointer[rules.Home]
	unsure atomic.Bool

	again []time.Duration
	wake  chan struct{}
	// reset ends with the next reset, and forget ends it.
	reset  context.Context
	forget context.CancelFunc
}

// kept is what is saved by name.
type kept struct {
	first *rules.Home
	home  *rules.Home
	status
}

// Settings are where the app keeps its things.
type Settings struct {
	Database string
	Broker   Broker
	// Data is the starting data, which a plain reset goes back to.
	Data []byte
	// Again is how long after each failed try a delivery is sent again.
	Again []time.Duration
}

// Open takes up the home where it was left, or begins with the starting data.
func Open(ctx context.Context, settings Settings) (*Store, error) {
	how, err := pgxpool.ParseConfig(settings.Database)
	if err != nil {
		return nil, err
	}
	// What a killed app left open lets go of its locks.
	how.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "10s"
	pool, err := pgxpool.NewWithConfig(ctx, how)
	if err != nil {
		return nil, err
	}
	s := &Store{
		turn: make(chan struct{}, 1), tables: pool, topics: &topics{broker: settings.Broker}, data: settings.Data,
		behind: true, again: settings.Again, wake: make(chan struct{}, 1),
	}
	s.reset, s.forget = context.WithCancel(context.Background())
	if err := s.begin(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) begin(ctx context.Context) error {
	if _, err := s.tables.Exec(ctx, tables); err != nil {
		return err
	}
	if err := s.topics.connect(); err != nil {
		return err
	}
	if err := s.topics.letRead(ctx); err != nil {
		return fmt.Errorf("the reader is not made: %w", err)
	}
	found, err := s.load(ctx)
	if err != nil {
		return err
	}
	if !found {
		_, err = s.Reset(ctx, nil)
		return err
	}
	return s.catchUp(ctx)
}

// Close lets go of Postgres and Kafka.
func (s *Store) Close() {
	s.forget()
	s.topics.close()
	s.tables.Close()
}

// enter waits for a turn, unless nobody waits for the answer any more.
func (s *Store) enter(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := s.settle(ctx); err != nil {
		s.leave()
		return err
	}
	return nil
}

func (s *Store) leave() { <-s.turn }

// settle reads again what is saved when the last change may or may not have been.
func (s *Store) settle(ctx context.Context) error {
	if !s.unsure.Load() {
		return nil
	}
	if _, err := s.load(ctx); err != nil {
		return err
	}
	s.behind = true
	s.unsure.Store(false)
	return nil
}

// Now is the home's time as it was last saved.
func (s *Store) Now() rules.Moment { return s.saved.Load().Now }

// adopt takes what was saved as what there is.
func (s *Store) adopt(next kept) {
	s.kept = next
	s.saved.Store(next.home)
}

// Read looks at the home as it was last saved. It waits for a turn only when that is not known.
func Read[T any](ctx context.Context, s *Store, look func(*rules.Home) (T, error)) (T, error) {
	if s.unsure.Load() {
		if err := s.enter(ctx); err != nil {
			var none T
			return none, err
		}
		s.leave()
	}
	return look(s.saved.Load())
}

// Write makes a change on a copy, saves it with its records and deliveries, and publishes them. A
// refused change leaves everything as it was.
func Write[T any](ctx context.Context, s *Store, act func(*rules.Home) (T, error)) (T, error) {
	var none T
	if err := s.enter(ctx); err != nil {
		return none, err
	}
	defer s.leave()
	home := s.home.Copy()
	answer, err := act(home)
	if err != nil {
		return none, err
	}
	if err := s.ready(ctx); err != nil {
		return none, err
	}
	next := s.kept
	next.home = home
	rows, err := next.take()
	if err != nil {
		return none, err
	}
	made, err := s.made(home, rows)
	if err != nil {
		return none, err
	}
	if err := s.keep(next, rows, made); err != nil {
		return none, err
	}
	return answer, s.send(rows)
}

// ready refuses a change while Kafka can't take its records.
func (s *Store) ready(ctx context.Context) error {
	if !s.behind {
		return nil
	}
	err := s.topics.broker.reach(ctx)
	if err == nil {
		err = s.catchUp(ctx)
	}
	if err != nil {
		log.Printf("Kafka can't be brought up to date: %v", err)
		return rules.Refuse(rules.KafkaDown, "Kafka can't be reached, so nothing was changed; try again later")
	}
	return nil
}

// send publishes what was just saved. Who asked may be gone, but the records go out all the same.
func (s *Store) send(rows []row) error {
	if len(rows) == 0 {
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), publishesWithin)
	defer stop()
	if err := s.topics.publish(ctx, rows); err != nil {
		s.behind = true
		log.Printf("%d records are not in Kafka yet: %v", len(rows), err)
		return rules.Refuse(rules.KafkaBehind, "the change was made, but its records are not in Kafka yet; they will "+
			"follow, so don't send it again")
	}
	return nil
}

// catchUp publishes every record that Kafka does not have yet, and no other. Topics that are from
// before a reset, gone or fuller than they can be are made anew first.
func (s *Store) catchUp(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, publishesWithin)
	defer stop()
	s.behind = true
	if err := s.topics.connect(); err != nil {
		return err
	}
	ends, err := s.topics.ends(ctx)
	if err != nil {
		return err
	}
	wrong := s.Stale
	for _, topic := range rules.Topics {
		end, there := ends[topic]
		wrong = wrong || !there || end > s.Places[topic]
	}
	if wrong {
		if err := s.topics.renew(ctx); err != nil {
			return err
		}
		ends = map[string]int{}
		fresh := s.kept
		fresh.Stale = false
		if err := s.keep(fresh, nil, nil); err != nil {
			return err
		}
	}
	var rows []row
	for _, topic := range rules.Topics {
		missing, err := s.rows(ctx, topic, ends[topic])
		if err != nil {
			return err
		}
		rows = append(rows, missing...)
	}
	if err := s.topics.publish(ctx, rows); err != nil {
		return err
	}
	s.behind = false
	return nil
}

// Run sends deliveries, and what Kafka lacks, until it is told to stop.
func (s *Store) Run(ctx context.Context) {
	go s.deliver(ctx)
	for sleep(ctx, time.Second) == nil {
		if err := s.follow(ctx); err != nil {
			log.Printf("Kafka is still behind: %v", err)
		}
	}
}

// follow brings Kafka up to date if it lacks records and answers again.
func (s *Store) follow(ctx context.Context) error {
	if err := s.enter(ctx); err != nil {
		return err
	}
	behind := s.behind
	s.leave()
	if !behind {
		return nil
	}
	if err := s.topics.broker.reach(ctx); err != nil {
		return err
	}
	if err := s.enter(ctx); err != nil {
		return err
	}
	defer s.leave()
	if !s.behind {
		return nil
	}
	return s.catchUp(ctx)
}

// Reset puts back the starting data, or loads other data until the next reset.
func (s *Store) Reset(ctx context.Context, data []byte) (rules.Moment, error) {
	if data == nil {
		data = s.data
	}
	home, err := loaded(data)
	if err != nil {
		return 0, err
	}
	if err := s.enter(ctx); err != nil {
		return 0, err
	}
	defer s.leave()
	if err := s.topics.broker.reach(ctx); err != nil {
		log.Printf("no reset: %v", err)
		return 0, rules.Refuse(rules.KafkaDown, "Kafka can't be reached, so nothing was changed; try again later")
	}
	next := kept{first: home, home: home, status: status{Stale: true}}
	rows, err := next.take()
	if err != nil {
		return 0, err
	}
	next.FirstPlaces = next.Places
	s.behind = true
	if err := s.save(func(ctx context.Context, tx pgx.Tx) error { return next.replace(ctx, tx, rows) }); err != nil {
		return 0, err
	}
	s.adopt(next)
	s.deliveries = nil
	s.forget()
	s.reset, s.forget = context.WithCancel(context.Background())
	if err := s.catchUp(context.WithoutCancel(ctx)); err != nil {
		log.Printf("the topics are not filled yet: %v", err)
		return 0, rules.Refuse(rules.KafkaBehind, "the data is loaded, but Kafka does not have it yet; it will follow")
	}
	return home.Now, nil
}

// take gives what the home told its places in the topics.
func (k *kept) take() ([]row, error) {
	places := map[string]int{}
	for topic, place := range k.Places {
		places[topic] = place
	}
	rows := make([]row, 0, len(k.home.Told))
	for _, one := range k.home.Told {
		body, err := plain(one.Body)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row{one.Topic, places[one.Topic], one.DeviceID, one.At, body})
		places[one.Topic]++
	}
	k.home.Told, k.Places = nil, places
	return rows, nil
}
