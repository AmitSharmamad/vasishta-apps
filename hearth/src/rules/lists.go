package rules

import (
	"cmp"
	"slices"
)

const pageSize = 50

// EventSearch narrows the events; what is nil or empty narrows nothing.
type EventSearch struct {
	From, To *Moment
	Type     string
	DeviceID *string
}

// FindEvents lists events, newest first, and says whether there are more (38, 39).
func (h *Home) FindEvents(search EventSearch, page int) ([]Event, bool, error) {
	if err := h.known(search.DeviceID); err != nil {
		return nil, false, err
	}
	if search.From != nil && search.To != nil && *search.From >= *search.To {
		return nil, false, Refuse(BadRange, "from must be before to")
	}
	found, more := newest(h.Events, page, func(one Event) bool {
		return (search.From == nil || one.At >= *search.From) && (search.To == nil || one.At < *search.To) &&
			(search.Type == "" || one.Type == search.Type) && (search.DeviceID == nil || one.DeviceID == *search.DeviceID)
	})
	return found, more, nil
}

// FindCommands lists commands, newest first.
func (h *Home) FindCommands(deviceID *string, status string, page int) ([]Command, bool, error) {
	if err := h.known(deviceID); err != nil {
		return nil, false, err
	}
	found, more := newest(h.Commands, page, func(one Command) bool {
		return (status == "" || one.Status == status) && (deviceID == nil || one.DeviceID == *deviceID)
	})
	return found, more, nil
}

// FindAlerts lists alerts, newest first: the seen ones, the others, or all.
func (h *Home) FindAlerts(seen *bool, page int) ([]Alert, bool) {
	return newest(h.Alerts, page, func(one Alert) bool { return seen == nil || *seen == (one.SeenAt != nil) })
}

// known refuses a device that does not exist; none at all is fine (40).
func (h *Home) known(id *string) error {
	if id == nil {
		return nil
	}
	_, err := h.device(*id)
	return err
}

// newest gives one page of those that fit, the last one first.
func newest[T any](all []T, page int, fits func(T) bool) ([]T, bool) {
	found, skip := []T{}, (page-1)*pageSize
	for at := len(all) - 1; at >= 0; at-- {
		if !fits(all[at]) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(found) == pageSize {
			return found, true
		}
		found = append(found, all[at])
	}
	return found, false
}

// Since lists the events and readings that an earlier state of this home did not have, by number.
func (h *Home) Since(earlier *Home) ([]Event, []Reading) {
	var readings []Reading
	for _, d := range h.Devices {
		readings = append(readings, h.Readings[d.ID][len(earlier.Readings[d.ID]):]...)
	}
	slices.SortFunc(readings, func(one, other Reading) int {
		return cmp.Or(cmp.Compare(len(one.ID), len(other.ID)), cmp.Compare(one.ID, other.ID))
	})
	return h.Events[len(earlier.Events):], readings
}
