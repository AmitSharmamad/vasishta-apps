# Quill: rules

**Status: written on 9 December 2026.**

A made-up stock market of twelve invented companies, and two accounts that trade on it: the depot, which holds Maya's shares, and paper, for practice. REST, JSON in and out, described by an OpenAPI 3.1 file. Prices also come as server-sent events. Money and orders are kept in MySQL, prices in ClickHouse.

The `Date` header of every answer is the app's own time, never the real one.

## Operations

| # | Call | What it does |
|---|---|---|
| 1 | `POST /oauth/token` | A token for the client: `read`, or `read trade` |
| 2 | `GET /market` | Open or closed, today's hours, the next open, the app's time |
| 3 | `GET /stocks` | Every stock: price now, today's open, high, low, change, volume, halted or not |
| 4 | `GET /stocks/{symbol}/candles` | Candles per minute or per day between two times |
| 5 | `GET /stream` | Server-sent events: each second's prices, and the market opening, closing and halting |
| 6 | `POST /stream/tickets` | A ticket that opens the stream once, for a page that can't send a header |
| 7 | `GET /accounts/{account}` | Cash, cash held by open orders, value of the shares, total |
| 8 | `GET /accounts/{account}/positions` | Shares held, what they cost, what they are worth |
| 9 | `POST /accounts/{account}/orders` | Buys or sells |
| 10 | `GET /accounts/{account}/orders` | Orders, newest first; `status` narrows the list |
| 11 | `DELETE /orders/{id}` | Cancels an open order |
| 12 | `GET /accounts/{account}/activity` | Fills, dividends, splits and starts, newest first |
| 13 | `POST /accounts/paper/reset` | Starts the paper account over |
| 14 | `GET /alerts` | Price alerts, waiting and gone off |
| 15 | `POST /alerts` | Tell me when a stock goes above or below a price |
| 16 | `DELETE /alerts/{id}` | Drops one |
| 17 | `POST /webhooks` | Sends fills and alerts to an address |
| 18 | `DELETE /webhooks/{id}` | Stops it |

`account` is `depot` or `paper`. `POST /oauth/token` and `GET /openapi.json` need no token. `DELETE` answers 204, the three `POST` that create answer 201, everything else 200.

## Sign-in

1. `POST /oauth/token` takes a form or JSON with `grant_type=client_credentials`, `client_id`, `client_secret` and `scope`, which is `read` or `read trade`; with none it is all the client may have. The token lasts 30 days of real time, and a reset leaves it, as good as its client in the data then: gone with it, read only with it.
2. Every other call sends `Authorization: Bearer <token>`. A missing, unknown or old token is 401 `not_signed_in`. Placing or cancelling an order, resetting paper, and changing alerts or webhooks need `trade`; a `read` token gets 403 `not_allowed`.

## The market

3. The market is open on weekdays from 09:00:00 to 17:29:59 Berlin time, except Good Friday, Easter Monday, 1 May, 24 to 26 December and 31 December.
4. The app's time runs at the speed of real time from the last reset, in whole seconds. `PUT /time` on the controls moves it forward, and everything due in between happens in order. The controls can also stop and start it.
5. While the market is open, every stock that is not halted has one price each second, rounded to the cent, with a volume of 1 to 400 shares. Nothing trades while it is closed.
6. Prices are drawn from the seed in the starting data and from what the controls made happen, nothing else: the same seed and the same happenings give the same prices, second by second, after a restart too.
7. A price is a fair value times a gap. Each second the gap shrinks a little, so that half of it is gone after five trading days, and moves by a draw that mixes one shared by all stocks with one of the stock's own. A stock's yearly volatility is between 10% and 40%; fair value creeps by the stock's yearly drift.
8. At each opening the gap moves once more, by at most 3%.
9. A stock whose price would move 8% or more from the day's open is halted for 5 minutes at that limit. A halt that runs past 17:29:59 ends at the close, and the stream says the stock goes on at the next opening.
10. History: daily candles for the `days` trading days before the start, and minute candles for the last `minute_days` of them, made from the same model.

## Orders

11. An order has `side` (`buy` or `sell`), `type` (`market`, `limit` or `stop`), `symbol`, `shares` (1 to 100,000), `limit` in euros for limit and stop, `until` (`day` or `cancelled`, `day` if left out) and a `client_order_id` of 1 to 64 characters.
12. A stop order only sells: when a price is at or below its `limit`, it becomes a market order at that same second.
13. A market order fills at the next price of its stock. A limit buy fills at a price at or below its limit, a limit sell at or above; it fills at that price, never worse than the limit. Every order fills whole, at one price, or not at all.
14. An order sent while the market is closed or the stock is halted waits. A day order still open at 17:29:59 expires; one placed after the close is for the next trading day.
15. The fee is €1 plus 0.1% of the value, rounded to the cent, half up. A buy costs value plus fee, a sell brings value minus fee.
16. An open buy holds cash: for a limit, shares times limit plus its fee; for a market order, shares times the last price plus 10%, plus its fee. An open sell holds shares. Cash and shares held can't be used by another order. An order that needs more than is free is refused with 422 `not_enough`, and nothing is kept.
17. A market buy that would cost more at its fill than it holds is refused at that moment, with the reason; what it held is free again. A sell whose shares are no longer there when it fills is refused the same way, so that nothing stops the clock.
18. The same `client_order_id` on the same account with the same order gives the same order back, with 200 rather than 201, and places nothing new. With a different order it is 409 `reused_id`.
19. Only an open order can be cancelled; otherwise 409 `not_open`. What it held is free again.
20. The price paid for a position is its average: a buy adds its value and fee to the cost, a sell takes away the same share of the cost. A position's `change_today` is its value now, less the value at the last close of the shares held then, less what today's buys paid, plus what today's sells brought, fees left out.

## Happenings

21. A split of `n` to 1 multiplies shares in every account and in open orders by `n`, and divides costs, limits and prices from then on by `n`. Value stays.
22. A dividend pays its cents per share at 09:00 on its day to every account, for the shares held at the close before.
23. Activity records every fill, dividend, split and paper start, with the cash after it.

## The paper account

24. Paper is a second account with the same market and rules and its own cash, shares, orders and activity. `POST /accounts/paper/reset` with `cash` from €100 to €1,000,000 cancels its open orders, sells nothing, drops its shares and activity, and starts it with that cash. Nothing in paper ever touches the depot, or the other way round.

## Alerts and webhooks

25. An alert has a `symbol` and `above` or `below` in euros. It goes off once, at the first price that crosses it, and then stays as gone off.
26. Webhooks get `order.filled`, `order.expired`, `order.refused` and `alert.went_off`, as JSON with `id`, `type`, `at` and `data`. Each carries `Quill-Signature: t=<real unix seconds>,v1=<hex HMAC-SHA256 of "t.body" with the webhook's secret>`. With no 2xx within 10 seconds it is sent again 10 seconds later and once more 60 seconds later.

## Stream

27. `GET /stream?symbols=QRVN.QX,TSLF.QX` sends an event `prices` each second the market trades, with `id` the app's Unix second and `data` `{"at", "prices":[{"symbol","price","volume"}]}`, and an event `market` when it opens, closes, or a stock is halted or goes on. Without `symbols`, every stock. A comment line comes every 15 seconds.
28. A client that comes back with `Last-Event-ID` first gets every `prices` event after that second, up to one trading day back.
29. A page sends `ticket=` instead of a token. A ticket opens the stream once, within 60 seconds of real time; a stream refused for its stocks leaves the ticket. A reset ends every stream, since the time goes back. A request with an `Origin` gets that origin back in `Access-Control-Allow-Origin` only if it is in `QUILL_ORIGINS`; by default that is `null`, a page in a sandbox.

## Lists and errors

30. Orders, activity and alerts come newest first, 50 to a page; `page` asks for the next ones and `more` says whether there are any.
31. Errors are `{"error": {"code", "message", "details"}}`: 400 `malformed`, 401 `not_signed_in`, 403 `not_allowed`, 404 `not_found`, 405 `wrong_method` (with `Allow`), 409 `reused_id` or `not_open`, 422 `not_enough` or `bad_range`.
32. Money in answers is in euros with two decimals, as a number. Times are written as Berlin shows them, with the offset.

## Test controls, on the second port

| Call | What it does |
|---|---|
| `POST /reset` | Puts back the starting data, or loads the data it is given; its orders must be ones the API would take, holding what the API holds |
| `PUT /time` | `{"now"}`: moves the time forward; every second in between happens in order |
| `PUT /clock` | `{"running": false}` stops the time, `true` lets it run again |
| `GET /changes` | Every account, position, order, activity, alert and webhook added, changed or deleted since the last reset |
| `GET /deliveries` | Every webhook sent, with its tries |
| `POST /happen` | `price` (`symbol`, `price`): the next price is that, and beyond the 8% band it halts the stock there; `halt` (`symbol`, `minutes`); `split` (`symbol`, `ratio` 2 to 10); `dividend` (`symbol`, `cents`, `on`) |
