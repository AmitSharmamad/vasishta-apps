package tests

import (
	"bufio"
	"bytes"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hearth/src/rules"
)

// servedEnv holds the database of a child process that serves a home until it is killed.
const servedEnv = "HEARTH_TEST_SERVED"

// TestServedUntilKilled does nothing in an ordinary run: it is the child of the tests that kill the app.
func TestServedUntilKilled(t *testing.T) {
	address := os.Getenv(servedEnv)
	if address == "" {
		return
	}
	a := open(t, address, "not used")
	fmt.Println("served", a.api, a.controls)
	select {}
}

// served runs a home in a child process. kill ends it as a crash would.
func served(t *testing.T, address string) (a *app, kill func()) {
	t.Helper()
	child := exec.Command(os.Args[0], "-test.run=^TestServedUntilKilled$")
	child.Env = append(os.Environ(), servedEnv+"="+address)
	told, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	kill = sync.OnceFunc(func() {
		if err := child.Process.Kill(); err != nil {
			t.Error(err)
		}
		// It always ends with an error, since it was killed.
		if err := child.Wait(); err == nil {
			t.Error("the child ended by itself")
		}
	})
	t.Cleanup(kill)
	lines := bufio.NewScanner(told)
	for lines.Scan() {
		if words := strings.Fields(lines.Text()); len(words) == 3 && words[0] == "served" {
			return &app{t: t, api: words[1], controls: words[2]}, kill
		}
	}
	t.Fatal("the child did not begin")
	return nil, nil
}

// post sends a request that may be cut off by the kill, and says whether it was answered with success.
func post(address string, body []byte) bool {
	request, err := http.NewRequest("POST", address, bytes.NewReader(body))
	if err != nil {
		return false
	}
	request.Header.Set("X-Hearth-Key", key)
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	answer.Body.Close()
	return answer.StatusCode == 201
}

// whole is a whole list, oldest first.
func (a *app) whole(name string) []record {
	a.t.Helper()
	all := []record{}
	for page := 1; ; page++ {
		answer := a.call("GET", fmt.Sprintf("/%s?page=%d", name, page), nil)
		all = append(all, list(answer, name)...)
		if answer["more"] == false {
			slices.Reverse(all)
			return all
		}
	}
}

// Four callers write while the app is killed. What was answered is there after it, and each topic holds
// exactly what the API lists, once and in order.
func TestAHardKillDuringWritesLosesNothingThatWasAnswered(t *testing.T) {
	address := newDatabase(t)
	first := open(t, address, busy())
	first.rule(record{"name": "Light", "event": "light_changed"})
	first.stop()
	random := rand.New(rand.NewSource(5))
	var lock sync.Mutex
	answered, sent := 0, 0
	for range 12 {
		a, kill := served(t, address)
		var group sync.WaitGroup
		for caller := range 4 {
			group.Add(1)
			go func() {
				defer group.Done()
				for turn := 0; ; turn++ {
					body := fmt.Sprintf(`{"action":"set_light","brightness":%d}`, 1+(caller*25+turn%25)%100)
					done := post(a.api+commandsOf(light), []byte(body))
					lock.Lock()
					sent++
					if done {
						answered++
					}
					lock.Unlock()
					if !done {
						return
					}
				}
			}()
		}
		time.Sleep(time.Duration(20+random.Intn(300)) * time.Millisecond)
		kill()
		group.Wait()
	}
	a := open(t, address, "not used")
	commands := a.whole("commands")
	t.Logf("%d sent, %d answered, %d kept", sent, answered, len(commands))
	if len(commands) < answered || len(commands) > sent || answered < 50 {
		t.Fatal("what was answered is not what was kept")
	}
	for name, topicName := range map[string]string{"events": rules.Events, "alerts": rules.Alerts} {
		held := []record{}
		for _, one := range topic(t, topicName) {
			held = append(held, one.value)
		}
		listed := []record{}
		for _, one := range a.whole(name) {
			listed = append(listed, without(one, "seen_at"))
		}
		expect(t, held, listed)
	}
}

// The app dies while the broker hangs on its last request, and is back before the broker goes on. RULES.md
// allows that this request's records come twice, and that a reset clears it. Nothing may be lost.
func TestKilledWhileTheBrokerHangs(t *testing.T) {
	address := newDatabase(t)
	first := open(t, address, busy())
	first.stop()
	for round := range 3 {
		a, kill := served(t, address)
		if !post(a.api+commandsOf(light), []byte(fmt.Sprintf(`{"action":"set_light","brightness":%d}`, 60+round))) {
			t.Fatal("the light was not set")
		}
		end := outage(t, []string{"pause", "kafka"}, []string{"unpause", "kafka"})
		go post(a.api+commandsOf(light), []byte(fmt.Sprintf(`{"action":"set_light","brightness":%d}`, 10+round)))
		time.Sleep(500 * time.Millisecond)
		kill()
		time.AfterFunc(500*time.Millisecond, end)
		now := open(t, address, busy())
		listed, held, twice := pick(now.whole("events"), "id"), map[any]bool{}, 0
		for _, one := range topic(t, rules.Events) {
			if held[one.value["id"]] {
				twice++
			}
			held[one.value["id"]] = true
		}
		t.Logf("%d events, %d of them twice", len(listed), twice)
		for _, id := range listed {
			if !held[id] {
				t.Errorf("%s is lost", id)
			}
		}
		now.control("POST", "/reset", nil)
		expect(t, len(topic(t, rules.Events)), len(now.whole("events")))
		now.stop()
	}
}
