# pkg/zetron (zetron-go)

Private Go SDK for the Zetron Acom CAD interfaces, used by Automax. It speaks
the raw TCP protocol directly, so no Windows or .NET (Zetron Messaging Adapter)
is needed. It uses only the Go standard library.

> **Confidential.** The protocol comes from Zetron documents marked
> "Proprietary & Confidential", and using it is subject to Zetron's Protocol
> License Agreement. Keep this module private: never publish it to a public
> repository or proxy.

| ICD | Service | Package | Default address |
|---|---|---|---|
| 025-9594 Rev D | Zetron Messaging Adapter: framing, Success/Fault | `frame`, `transport`, `messages` | – |
| 025-9595 Rev L | Acom Console Software: commands to a console | `acs` | `tcp://<console>:22025/AcomConsole.Cad` |
| 025-9626 Rev K | NMS / Surveyor: event feed | `nms` | `tcp://<host>:30203/Acom.Cad` |

## Packages

```
frame/      ZM<len>|<payload> framing, UTF-16 LE/BE (+ UTF-8 for diagnostics)
transport/  self-healing TCP client: reconnect with back-off, id correlation, inactivity
messages/   XML types for every request, reply and event; validation; tolerant parsing
acs/        console client: Do(command), Status, WaitOnline, LogOn, unsolicited faults
nms/        Surveyor feed: subscribe, typed events, re-subscribe after reconnect
simulator/  fake console + Surveyor for tests and demos
test/zetron/zetron-sim   runnable simulator with a control page
test/zetron/zetronctl    command-line client for commissioning and troubleshooting
```

## Console commands (acs)

```go
c := acs.New("10.0.5.21:22025", acs.Options{Requester: "automax"})
c.Start(ctx)
defer c.Close()

if err := c.LogOn(ctx, "dispatcher1", password, "Dispatcher", ""); err != nil { ... }
if _, err := c.WaitOnline(ctx, 5*time.Second); err != nil { ... } // can take minutes

err := c.Do(ctx, &messages.CallRadio{
    RadioUnitID: "310000800000022",
    Network: messages.Network{Kind: messages.NetTETRA, Line: "657", Priority: "normal", Mode: "halfDuplex"},
})
var fault *messages.Fault          // console answered FaultResponse
var invalid *messages.ValidationError // command rejected before sending
switch {
case errors.As(err, &fault):
case errors.As(err, &invalid):
case errors.Is(err, transport.ErrNotConnected), errors.Is(err, transport.ErrConnectionLost):
}
```

All 26 console messages are in `messages/acs.go`. Each one checks the ICD rules
before it is sent. Examples: which networks need a line, the allowed priorities
for each network, patch and conference numbers 1–6, and dial strings of 20
characters or fewer.

## Surveyor events (nms)

```go
feed := nms.New("10.0.5.10:30203", nms.Options{
    Subscriptions: []messages.Subscription{
        {Name: messages.EventCallData, Category: messages.CategoryAll},
        {Name: messages.EventCli, Category: "Radio", Resources: "1-100"},
    },
    TimeZone: riyadh, // EventTime carries no zone
})
feed.Start(ctx)
defer feed.Close()

for ev := range feed.Events() {
    if cd := ev.Message.CallData; cd != nil {
        cli, _ := cd.Field(messages.FieldCLI)
        state, _, _ := cd.EnumField(messages.FieldState)   // e.g. {13 Ringing}
        loc, hasLoc, _ := cd.LocationField()
        version, _, _ := cd.IntField(messages.FieldVersion) // ignore older versions
    }
}
```

Surveyor does not restore a dropped session. The feed reconnects and sends the
`MessageRequest` again by itself.

## Simulator

```bash
go run ./test/zetron/zetron-sim                 # :22025 console, :30203 Surveyor, page on http://127.0.0.1:8099
go run ./test/zetron/zetron-sim -require-online -online-delay 30s -console 4 -encoding utf16be
```

The page can:
- start a call (normal or emergency, with location) and answer, end or miss it;
- send Cli and PTT events;
- make the next command fail;
- send a PTT-override fault;
- drop all connections.

The same actions are available as JSON endpoints under `/__sim/` (`calls`,
`calls/answer`, `calls/end`, `calls/miss`, `cli`, `ptt`, `fault`, `fail-next`,
`drop`, `state`, `log`).

## zetronctl

```bash
zetronctl status -acs 10.0.5.21:22025
ZETRON_PASSWORD=... zetronctl logon -acs 10.0.5.21:22025 -user dispatcher1 -wait
zetronctl send   -acs 10.0.5.21:22025 '<SelectLine><line>10</line></SelectLine>'
zetronctl events -nms 10.0.5.10:30203 -sub CallData:All -sub LineAction:Radio
```

## Using it from Automax-Backend

The SDK lives inside this repo (the Docker build only sees this folder), so
import it directly:

```go
import "github.com/automax/backend/pkg/zetron/acs"
```

The tools are `go run ./test/zetron/zetron-sim` and `go run ./test/zetron/zetronctl`.
The fire-station alarm uses it in `internal/services/zetron_station_alarm.go`.

## Tests

```bash
go test -race ./...
```

The tests cover:
- every example in ICD 025-9595, encoded and decoded;
- the ICD's FaultResponse, StatusResponse (malformed as printed), CadMessage and CallData samples;
- framing edge cases;
- reconnection and re-subscription, request correlation and inactivity, all against the simulator over real TCP sockets.

## UNCONFIRMED: ask Zetron

The defaults below follow the ICDs where they are clear and are configurable
where they are not:

1. **UTF-16 byte order.** The default is little-endian (`frame.UTF16LE`). Set `transport.Options.Encoding` to change it. A byte order mark is honoured either way.
2. **Service path.** It is unclear how `/AcomConsole.Cad` or `/Acom.Cad` is sent on a raw socket. Nothing is sent today; the client simply connects to host:port.
3. **Heartbeat or handshake.** None is documented. `InactiveAfter` reports inactivity (like the ZMA's ChannelInActive) but does not disconnect.
4. **Patch message name.** `AddToPatch` vs `AddLineToPatch`: the default is `AddLineToPatch`. Set `messages.AddLineToPatchElement = "AddToPatch"` if the console rejects it.
5. **Echoed ids.** If replies come back without the request `id`, they are matched to the oldest pending request.
6. **CallLocation text format.** Documented as `Location-'Lat'/'Long'`; quoted and unquoted forms are both accepted.
7. **EventTime time zone.** EventTime has no zone. Set `nms.Options.TimeZone`.
8. **RadioData.** Only available on Acom up to ASB30.2.
