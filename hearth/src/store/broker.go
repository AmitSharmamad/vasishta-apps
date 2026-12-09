package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"hearth/src/rules"
)

const (
	writer = "hearth"
	// Reader is the user who can only read.
	Reader = "hearth-reader"
	// scramRounds is how often a password is hashed.
	scramRounds   = 4096
	betweenAsks   = 100 * time.Millisecond
	reachedWithin = 3 * time.Second
)

// Broker is how the app reaches Kafka.
type Broker struct {
	Address        string
	Password       string
	ReaderPassword string
}

// topics writes the three topics. It is the only one that does.
type topics struct {
	broker Broker
	client *kgo.Client
	admin  *kadm.Client
}

// connect drops what the last connection was doing, so that nothing of it arrives later.
func (t *topics) connect() error {
	t.close()
	client, err := t.broker.signIn()
	if err != nil {
		return err
	}
	t.client, t.admin = client, kadm.NewClient(client)
	return nil
}

func (b Broker) signIn() (*kgo.Client, error) {
	return kgo.NewClient(
		kgo.SeedBrokers(b.Address),
		kgo.SASL(scram.Auth{User: writer, Pass: b.Password}.AsSha256Mechanism()),
		kgo.DialTimeout(reachedWithin),
		kgo.RequestTimeoutOverhead(reachedWithin),
		// Plain records, so that the simplest reader can read them.
		kgo.ProducerBatchCompression(kgo.NoCompression()),
	)
}

// reach finds out whether the broker answers. It needs no turn, so nobody has to wait for it.
func (b Broker) reach(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, reachedWithin)
	defer stop()
	client, err := b.signIn()
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Ping(ctx)
}

func (t *topics) close() {
	if t.client != nil {
		t.client.Close()
	}
}

// letRead makes the user who can read the topics, and do nothing else.
func (t *topics) letRead(ctx context.Context) error {
	made, err := t.admin.AlterUserSCRAMs(ctx, nil, []kadm.UpsertSCRAM{{
		User: Reader, Mechanism: kadm.ScramSha256, Iterations: scramRounds, Password: t.broker.ReaderPassword,
	}})
	if err := errors.Join(err, made.Error()); err != nil {
		return err
	}
	rights := kadm.NewACLs().Allow("User:"+Reader).Topics(rules.Topics...).Groups("*").
		ResourcePatternType(kadm.ACLPatternLiteral).Operations(kadm.OpRead, kadm.OpDescribe)
	given, err := t.admin.CreateACLs(ctx, rights)
	if err != nil {
		return err
	}
	for _, one := range given {
		err = errors.Join(err, one.Err)
	}
	return err
}

// renew makes the topics anew, empty and from offset 0. The broker drops the groups' positions with them.
func (t *topics) renew(ctx context.Context) error {
	gone, err := t.admin.DeleteTopics(ctx, rules.Topics...)
	if err != nil {
		return err
	}
	for _, one := range gone {
		if one.Err != nil && !errors.Is(one.Err, kerr.UnknownTopicOrPartition) {
			return fmt.Errorf("topic %s is not deleted: %w", one.Topic, one.Err)
		}
	}
	forever := "-1"
	keep := map[string]*string{"retention.ms": &forever, "retention.bytes": &forever, "cleanup.policy": kadm.StringPtr("delete")}
	// The broker may still be at deleting an old one, so what is not made is asked for again.
	for missing := rules.Topics; len(missing) > 0; {
		made, err := t.admin.CreateTopics(ctx, 1, 1, keep, missing...)
		if err != nil {
			return err
		}
		missing = nil
		for _, one := range made {
			if errors.Is(one.Err, kerr.TopicAlreadyExists) {
				missing = append(missing, one.Topic)
			} else if one.Err != nil {
				return fmt.Errorf("topic %s is not made: %w", one.Topic, one.Err)
			}
		}
		if err := sleep(ctx, time.Duration(len(missing))*betweenAsks); err != nil {
			return err
		}
	}
	// What the client knows of the old topics is wrong now.
	return t.connect()
}

func sleep(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}

// ends is how many records each topic holds, with nothing for a topic that is not there.
func (t *topics) ends(ctx context.Context) (map[string]int, error) {
	listed, err := t.admin.ListTopics(ctx, rules.Topics...)
	if err != nil {
		return nil, err
	}
	ends := map[string]int{}
	for _, one := range listed {
		if errors.Is(one.Err, kerr.UnknownTopicOrPartition) {
			continue
		}
		found, err := t.admin.ListEndOffsets(ctx, one.Topic)
		if err := errors.Join(one.Err, err, found.Error()); err != nil {
			return nil, err
		}
		ends[one.Topic] = int(found[one.Topic][0].Offset)
	}
	return ends, nil
}

// publish writes rows in their order and checks that each has its place.
func (t *topics) publish(ctx context.Context, rows []row) error {
	records := make([]*kgo.Record, 0, len(rows))
	for _, one := range rows {
		records = append(records, &kgo.Record{
			Topic: one.topic, Key: []byte(one.deviceID), Value: one.body, Timestamp: one.at.Time(),
		})
	}
	written := make(chan error, 1)
	go func() { written <- t.client.ProduceSync(ctx, records...).FirstErr() }()
	select {
	case err := <-written:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		// A record on its way can't be called back, only cut off.
		t.close()
		return ctx.Err()
	}
	for at, one := range rows {
		if int(records[at].Offset) != one.place {
			return fmt.Errorf("a record of %s is at %d and not at %d", one.topic, records[at].Offset, one.place)
		}
	}
	return nil
}
