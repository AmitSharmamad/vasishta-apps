# Bank: rules

**Status: written on 8 December 2026, from PLAN.md.**

One user's bank: a current account, a savings account, one card, the people they pay, transfers, standing orders and statements. gRPC, described by `proto/bank.proto`.

The `date` header of every answer is the app's own time, never the real one.

A page in a browser may call from any origin, with gRPC-Web at the same address and the same sign-in: `OPTIONS` is answered with 204 and the CORS headers, which every answer carries.

## Operations

| # | Method | What it does |
|---|---|---|
| 1 | `GetAccounts` | Both accounts, the card, and what is left of today's limit |
| 2 | `GetStatement` | An account's entries between two days, streamed one by one |
| 3 | `ListPayees` | The people and companies the user can pay |
| 4 | `AddPayee` | Adds one |
| 5 | `CreatePayment` | Pays a payee or moves money between the two accounts, today or on a later day |
| 6 | `GetPayment` | One payment and its status |
| 7 | `ListPayments` | Payments, newest first, by status if given |
| 8 | `CancelPayment` | Cancels a payment that has not settled |
| 9 | `CreateStandingOrder` | Pays a payee again and again |
| 10 | `ListStandingOrders` | The standing orders, with the next day each one runs |
| 11 | `CancelStandingOrder` | Stops one |
| 12 | `SetCardFrozen` | Freezes or unfreezes the card |

## Words

- Money is a whole number of cents, in euros. `23840` is €238.40.
- Days are `2027-03-31`. The bank's day is the day in Berlin. Times are UTC.
- The accounts are `current` and `savings`. Payees are `payee_3`, payments `pay_12`, standing orders `order_2`, statement entries `entry_40`.
- A **working day** is Monday to Friday, except the bank holidays in the data.

A payment's status:

| Status | Meaning |
|---|---|
| `SCHEDULED` | Waits for its day; no money is held |
| `PENDING` | On its way; the money is held |
| `SETTLED` | Done |
| `FAILED` | Did not go through; `failure` says why |
| `CANCELLED` | Stopped by the user |

## Rules

### Balances

1. `balance` is the sum of the account's statement entries. `available` is the balance less what is held for pending payments and pending card payments.
2. `available` never goes below zero. There is no overdraft.
3. An entry is written only when money has moved: when a payment settles, a card payment settles, or money comes in. A pending, failed or cancelled payment has no entry. An entry names the other side and gives its IBAN. For a move between the user's own accounts the other side is `Savings account` or `Current account`, and the entry of the account that pays is written first. For a card payment it is the shop, with no IBAN. `payment_id` is empty for card payments and money that comes in.

### Payments

4. An amount is 1 to 1000000000 cents. A `reference` is 140 characters at most and may be empty. Both hold for payments, standing orders, card payments and money that comes in.
5. A payment for today to a payee becomes `PENDING` at once and its money is held.
6. A pending payment settles at 06:00 in Berlin on the next working day after the day it became pending. A payment made on Friday settles on Monday, or later if Monday is a holiday.
7. A payment between the user's own two accounts settles at once, on any day, when it is for today.
8. Payees are paid from `current` only. Savings can only be moved to `current`. A payment names exactly one of a payee and the user's other account. Anything else is `BAD_ACCOUNT`.
9. A payment for today with more than `available` is refused, and no payment is made.
10. A payment whose payee's account is closed when it should settle becomes `FAILED` with `ACCOUNT_CLOSED`, and the held money is free again.

### Later days

11. `day` is today or up to 365 days later. With no `day` it means today.
12. A payment for a later day is `SCHEDULED`. Money and limit are not checked until its day.
13. A scheduled payment goes out at 06:00 in Berlin on its day. If that is not a working day, it goes out on the next working day. `day` stays as asked, and `goes_out` shows the real day. A payment for today goes out at once, on any day. This holds for moves between the user's own accounts too.
14. When it goes out it follows rules 5 to 8 as if made then, except that a lack of money makes it `FAILED` with `NO_MONEY` and the limit makes it `FAILED` with `OVER_LIMIT`. When both apply, it is `NO_MONEY`. It is not tried again. `settles` is the day a payment will settle or did settle. It is empty when the payment is `FAILED` or `CANCELLED`.

### The daily limit

15. At most 200000 cents go to payees in one Berlin day. A payment counts on the day it becomes pending.
16. Moves between the user's own accounts and card payments do not count.
17. A payment for today that would pass the limit is refused, and no payment is made. The error gives what is left.
18. Cancelling a pending payment gives its amount back to the day it counted on. A failed settlement does not. A settlement always falls on a later day than the one the payment counted on, so it never changes what is left of the limit on its own day.

### Sent twice

19. `CreatePayment` and `CreateStandingOrder` need a `request_id` of 1 to 64 characters. The same id with the same message gives back the first result as it is now and makes nothing new. The same id with another message is refused. Messages are compared field by field as they were sent, so no `day` and today's date are not the same. The id is looked up before any other field is checked, except that a number the contract's enums do not have is refused first, even when the id is known (rule 38). The id is kept until the next reset.
20. A `request_id` whose request was refused can be used again. The two methods keep their ids apart.

### Cancelling

21. A `SCHEDULED` or `PENDING` payment can be cancelled. One that is `SETTLED`, `FAILED` or `CANCELLED` can't.

### Payees

22. A payee has a name and an IBAN. Spaces around the name are dropped, and it is then 1 to 70 characters. Spaces in the IBAN are dropped and letters made capital. It must then be two letters, two digits and 11 to 30 letters or digits; a German one is 22 long. The two check digits are not checked, since every IBAN here is made up.
23. The same IBAN can't be added twice, and the user's own accounts can't be added (`BAD_IBAN`). Two payees may have the same name.
24. The bank does not check that the name belongs to the IBAN.

### Standing orders

25. A standing order pays one payee from `current`, `WEEKLY` or `MONTHLY`, from `first_day`, which is later than today and 365 days away at most. `last_day` is optional and not before `first_day`.
26. A monthly order falls on the day of the month of `first_day`. In a month without that day, it falls on the month's last day.
27. Each time it falls due, it makes a payment that goes out at 06:00 on that day, or on the next working day if it is not one. The payment is made on the morning it goes out, not before. Its `day` is the day it fell due. The order's `next_day` is the day its next payment goes out. Rule 14 decides what happens to it. The order goes on after a failed one.
28. A day that falls after `last_day` makes no payment. A day on or before `last_day` does, even when rule 27 moves it past `last_day`.
29. Cancelling an order stops future payments. One that is already pending stays. An order has ended once the payment for its last day on or before `last_day` has been made. Until then it can be cancelled, even when that day is past and rule 27 has moved the payment to a later morning. Cancelling an ended or a cancelled order is refused with `TOO_LATE`. Both are still listed.

### The card

30. A card payment is taken from `current`. It is held at once and settles at 06:00 on the second working day after the day it was made.
31. A card payment is declined when the card is frozen or `available` is too low. A declined one leaves nothing behind but its record under `GET /changes`.
32. Freezing does not stop card payments already pending. Freezing a frozen card changes nothing and is not an error.

### Order at 06:00

33. On one morning, pending payments and card payments settle first, in the order they were made. A scheduled payment was made when the user asked for it, not when it went out. Then scheduled payments go out, by their number. Then standing orders run, by their number.

### Statements

34. `GetStatement` takes `from_day` and `to_day`, both needed, both included, 366 days apart at most. `to_day` is not before `from_day` and may be in the future. Entries come oldest first, in the order they were written, and `day` is the Berlin day of that. Each has the balance after it.
35. `contains` keeps only the entries whose name or reference holds that text, capitals or not.

### Requests

36. A refused request changes nothing.
37. `ListPayments` goes by number, highest first, 50 to a page. `page` counts from 1, and 0 or none is the first page. A page past the end is empty. `card_payments` holds the pending card payments, newest first, on the first page, when `status` is `PENDING` or left out. Payees and standing orders are listed by their number, lowest first. `contains` in `ListPayees` keeps only the payees whose name holds that text, capitals or not.
38. When several things are wrong, the first of these is the error: the sign-in; a number that the contract's enums do not have; a `request_id` that is malformed or was used for another message; the other fields, in the order of the message in `bank.proto`; a payee that does not exist; `NO_MONEY`; `OVER_LIMIT`.
39. A text's length is counted in characters, not bytes.

## Errors

The gRPC status says the kind. The message starts with a code, then says what is wrong, as `OVER_LIMIT: 35000 cents are left of today's limit`.

| Status | Codes |
|---|---|
| `INVALID_ARGUMENT` | `BAD_AMOUNT`, `BAD_DAY`, `BAD_IBAN`, `BAD_TEXT`, `BAD_ACCOUNT`, `BAD_REQUEST_ID`, `BAD_FREQUENCY`, `BAD_STATUS`, `BAD_PAGE` |
| `UNAUTHENTICATED` | `NOT_SIGNED_IN` |
| `NOT_FOUND` | `NO_PAYEE`, `NO_PAYMENT`, `NO_ORDER` |
| `ALREADY_EXISTS` | `PAYEE_EXISTS`, `REQUEST_ID_USED` |
| `FAILED_PRECONDITION` | `NO_MONEY`, `OVER_LIMIT`, `TOO_LATE` |

## Sign-in

- OAuth with a sign-in page, a code and PKCE, on the same port as gRPC: `/oauth/authorize` and `/oauth/token`. The page approves the one test user at once and sends the browser back.
- A token lasts five minutes of real time and is renewed with a refresh token. Each call carries it as `authorization: Bearer ...`.
- A reset keeps the sign-ins. A restart of the app ends them.
- A missing, wrong, expired or revoked token gets `UNAUTHENTICATED`. A revoked refresh token gets `invalid_grant`.
- `GET /spec.json` on the same port gives the file that installs the app. It needs no sign-in.

## What can happen from outside

`POST /happen` on the test controls takes a `name` and its fields. `reference` may be left out.

| Name | Fields | What it does |
|---|---|---|
| `card_payment` | `cents`, `shop`, `reference` | A shop charges the card; rules 30 and 31 decide |
| `money_in` | `cents`, `payer`, `iban`, `reference` | Money arrives in `current` at once |
| `close_account` | `iban` | The account with that IBAN closes; payments to it fail when they should settle. It can't be the user's own, and closing it again changes nothing |
| `expire_tokens` | | Every access token runs out now; the refresh token still works |
| `revoke_sign_in` | | Every access and refresh token stops working |

`shop` and `payer` follow the rule for a payee's name, and `iban` follows rule 22. The reply is the new record.

An error here is `{"error": {"code": "...", "message": "..."}}`: 400 for what is `INVALID_ARGUMENT` above, and for `MALFORMED` (a body that is not JSON of the right form), `BAD_TIME` (time moved back) and `BAD_DATA`. Data for `POST /reset` that has the right form but breaks any rule is always `BAD_DATA`, with the rule's own code inside the message. So is data whose `now` is before its last history step.

`GET /changes` compares the data at the last reset with the data now. What was changed and changed back is not listed, such as a card that was frozen and unfrozen again. The kinds come in this order, each by number: `card`, `payee`, `payment`, `card_payment`, `standing_order`, `entry`, `closed_account`. A standing order's `runs` counts the days that have made their payment. A card payment's status is `PENDING`, `SETTLED` or `DECLINED`.

## What must always hold

The random tests check these after every action:

1. `available` is never below zero, on either account.
2. Each account's balance is the sum of its entries, and each entry's `balance_after` is the one before it plus its amount.
3. Moving money between the two accounts never changes their total.
4. Each payment to a payee has one entry when `SETTLED` and none otherwise. A move between accounts has two when `SETTLED`, which add up to zero.
5. No day has more than 200000 cents of payments to payees that count on it.
6. A refused request left the data as it was.
7. The same actions from the same start give the same data.
8. Moving the time in one step or in many gives the same data.

## Starting data

- The app's date is Monday 22 March 2027, 09:00 in Berlin. Good Friday, 26 March, and Easter Monday, 29 March, are bank holidays. So were 25 December and 1 January.
- The data is a history: what the user, shops and payers did since the account was opened on 21 September 2026, each with its time in Berlin. Loading it does all of it again by the rules above, 06:00 by 06:00. It is refused if a step is refused or if the balances do not come to those the data gives.
- About six months of entries: salary, rent, shops, travel and bills.
- Eight payees, two of them with nearly the same name.
- Four standing orders, one ended and one that will fail for lack of money unless money is moved.
- Some payments pending, scheduled, failed and cancelled.

## Left out

Loans, several currencies, disputes, direct debits, instant payments, interest, fees and a second card.
