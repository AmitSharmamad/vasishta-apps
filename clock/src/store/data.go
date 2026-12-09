package store

import (
	"encoding/json"
	"errors"

	"clock/src/given"
	"clock/src/rules"
)

// loaded plays the data's acts through the rules, so data that breaks one is refused.
func loaded(data []byte) (rules.Book, error) {
	top, err := given.Object(data)
	if err != nil {
		return rules.Book{}, err
	}
	now, acts := top.Inner("now"), given.List[json.RawMessage](top, "acts")
	if err := top.End(); err != nil {
		return rules.Book{}, err
	}
	ends, err := given.Object(now)
	if err != nil {
		return rules.Book{}, err
	}
	local, zone := ends.Needed("local"), ends.Needed("time_zone")
	if err := ends.End(); err != nil {
		return rules.Book{}, err
	}
	var book *rules.Book
	if acts != nil {
		for place, act := range *acts {
			if err := play(&book, zone, act); err != nil {
				return rules.Book{}, placed(err, place)
			}
		}
	}
	if err := forward(&book, local, zone); err != nil {
		return rules.Book{}, err
	}
	return *book, nil
}

// forward moves a book to a local time, or begins one there.
func forward(book **rules.Book, local, zone string) error {
	if *book == nil {
		begun, err := rules.NewBook(local, zone)
		*book = &begun
		return err
	}
	to, err := rules.LocalMoment(local, zone)
	if err != nil {
		return err
	}
	_, err = (*book).Forward(to)
	return err
}

func play(book **rules.Book, zone string, text []byte) error {
	act, err := given.Object(text)
	if err != nil {
		return err
	}
	if err := forward(book, act.Needed("at"), zone); err != nil {
		return err
	}
	return perform(*book, act.Needed("do"), act)
}

func perform(book *rules.Book, name string, act *given.Fields) error {
	switch name {
	case "add_alarm":
		alarm, err := given.Alarm(act.Inner("alarm"))
		if err != nil {
			return err
		}
		_, err = book.AddAlarm(alarm)
		return errors.Join(act.End(), err)
	case "change_alarm":
		change, err := given.AlarmChange(act.Inner("change"))
		if err != nil {
			return err
		}
		_, err = book.ChangeAlarm(act.Needed("id"), change)
		return errors.Join(act.End(), err)
	case "delete_alarm":
		err := book.DeleteAlarm(act.Needed("id"))
		return errors.Join(act.End(), err)
	case "add_timer":
		label, seconds, err := given.Timer(act.Inner("timer"))
		if err != nil {
			return err
		}
		book.AddTimer(label, seconds)
		return act.End()
	case "pause", "resume":
		state := map[string]string{"pause": rules.Paused, "resume": rules.Running}[name]
		_, err := book.SetTimer(act.Needed("id"), state)
		return errors.Join(act.End(), err)
	case "delete_timer":
		err := book.DeleteTimer(act.Needed("id"))
		return errors.Join(act.End(), err)
	case "snooze", "dismiss":
		ring, err := book.LatestRing(act.Needed("of"))
		if err != nil {
			return err
		}
		if name == "snooze" {
			_, err = book.Snooze(ring, act.Minutes())
		} else {
			_, err = book.Dismiss(ring)
		}
		return errors.Join(act.End(), err)
	}
	return rules.Refuse(rules.Malformed, "'%s' is not something an act can do", name)
}

// placed says which act was refused, counted from 1.
func placed(err error, place int) error {
	var refused *rules.Refused
	if errors.As(err, &refused) {
		return rules.Refuse(refused.Code, "act %d: %s", place+1, refused.Message)
	}
	return err
}
