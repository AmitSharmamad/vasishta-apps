package rules

import "slices"

const (
	flightKind = "flight"
	hotelKind  = "hotel"
	light      = "light"
	freeCancel = "free_cancel"
	prepaid    = "prepaid"
)

// fare is what a booking was sold under; it decides the fees.
type fare struct {
	name string
	kind string
	// Cents for each person and flight; a stay's fee is its first night instead.
	change, cancel int
	// percent is added to the percentage of the day.
	percent int
	terms   string
}

// nothingBack is a cancel fee above any price.
const nothingBack = 1 << 40

// fares stand in the order that decides between offers with the same price.
var fares = []fare{
	{
		name: light, kind: flightKind, change: 7500, cancel: nothingBack,
		terms: "A change costs 7500 cents per person and flight plus the price difference, and a cheaper flight gives nothing back. Cancelling gives nothing back.",
	},
	{
		name: "standard", kind: flightKind, change: 4000, cancel: 6000,
		terms: "A change costs 4000 cents per person and flight plus the price difference. Cancelling costs 6000 cents per person and flight; the rest is refunded.",
	},
	{
		name: "flex", kind: flightKind,
		terms: "Changes are free and only the price difference is paid or given back. Cancelling is free.",
	},
	{
		name: freeCancel, kind: hotelKind,
		terms: "Free to change or cancel until free_to_cancel_until. After that either costs the first night. Paid by card now or at the hotel.",
	},
	{
		name: prepaid, kind: hotelKind, percent: -15,
		terms: "Paid by card now. It can't be changed, and cancelling gives nothing back.",
	},
}

func fareAt(name string) int {
	return slices.IndexFunc(fares, func(one fare) bool { return one.name == name })
}

func fareNamed(name string) fare { return fares[fareAt(name)] }

func faresFor(kind string) []fare {
	return slices.DeleteFunc(slices.Clone(fares), func(one fare) bool { return one.kind != kind })
}
