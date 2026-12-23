# Flows

[specrig-go](../../README.md) · the waffle adapter

A flow is what happens after one way in: the route, command or message from outside, every service it reaches, what each sends on, and in which of its cases. Waffle writes flows from two records and never from prose:

| file | written from | written by |
|---|---|---|
| `tests/surface.yaml` | the service's code: what it publishes, consumes, serves and calls | `go tool specrig surface`, which the `generate` target runs |
| `tests/flows.yaml` | the component suite: every input a case sent, and what the service sent on | `harness.Main`, after every whole run of the suite |
| an index and one page per input, beside it | the two above, for every service below a root | `specrig-flows` |

Each is an artifact, like `AGENTS.md`: whatever has its source rewrites it, and nothing compares it on the way. A stale one is a diff, so CI runs `make generate` and `make test` — and, in a monorepo, `specrig-flows` — then `git diff --exit-code`, among [what else is worth running there](../../README.md#in-ci).

The records are specrig's format, which a web app's harness writes too. Each says so first, as an OpenAPI document does under `openapi:` — `specrig: surface/1`, `specrig: flows/2` — and what a record cannot learn from the code goes into `specrig.yaml` beside it, which exists only where there is something to declare.

The code says what *can* happen, the suite what the cases *make* happen. Each alone misleads: the code cannot tell a path that runs from one that cannot, and the suite is silent about what no case reaches. Read together, the difference between them is the list of gaps.

## The code's record

```
go tool specrig surface
```

writes `tests/surface.yaml` from the module's code; the `generate` target runs it, so the record follows every edit. What is recorded is what the libraries a service talks through receive as the name of a message:

| | recognised at |
|---|---|
| publishes | `outbox.Publisher.Publish`/`Enqueue`, `amqp.Publisher.Publish`, the `amqp091` channel's `Publish*` |
| consumes | `amqp` `Bind`, the `amqp091` channel's `QueueBind`, the `Keys` of a `scribus.Handler` or `BatchHandler` |
| serves | `grpc` `RegisterService` (by the `_ServiceDesc` it is given), and every route of a `github.com/ribora/http/server` mux under its group prefixes |
| calls | `grpc` `Invoke` and `NewStream` — a generated client's own calls — and requests through `github.com/ribora/http/client`, a variable path segment written `{}`, a path with no constant part at all written `external` |
| domains | in a modular monolith, a call from `domain/A/adapter` to a `domain/B/service` type the container wires in: `rent → invoice: Invoices.Issue` |

A service's own interface in front of one of those — its `Publisher` over the outbox — counts as the library, and a wrapper function is followed to its callers. A name that is not a constant at the end of that chain is refused: it is a contract, and a contract has a name. The one exception is an HTTP request whose whole address comes from data — a supplier's file URL — which is recorded as `GET external` and lands outside the set.

A group prefix configuration sets is the other exception, and it is declared: the router's field goes under `flows.prefixes` in `specrig.yaml`, keyed as the refusal names it, and the routes under it are recorded under `{}`:

```yaml
# specrig.yaml
flows:
  prefixes:
    - transport/http.router.prefix
```

`GET {}/*` is a way in no request of the set lands on, since where it sits cannot be told. The record refuses a key no group prefix reads, so one left behind by a rename fails rather than lingers.

A record may also group HTTP requests by the client that sends them, under `clients`, keyed by where the client lives in the code:

```yaml
clients:
  lib/http-client.httpClient:
    - GET /customers/contracts/{}
    - GET /rest/prices
```

A client has one base URL, and the base URL is configuration, so no record says where it points. Every client still has a **host**, and the check fails on one without:

- **told by the set** — the service whose routes take the most of the client's requests. Each of them lands there alone: a wildcard route of another service that happens to fit one does not compete.
- **named in the caller's `specrig.yaml`** — for a party outside the set, and for the last resort inside it: two services the set cannot tell apart, though the domains they live on can.

```yaml
# specrig.yaml
flows:
  clients:
    domain/template/adapter.bladeRunner.client: bladerunner
    domain/catalog/adapter.download.client: suppliers   # any URL from data
    lib/http-client.httpClient: apostle                 # only on a tie
```

The key is the one the record writes, so it is copied, not made up. A name outside the set is a party, and its requests are reported outside under it; a service of the set is the host its requests are checked against. The check refuses a name it does not need — the set tells the same host, or the record has no such client — so a declaration exists only where there is no way out, and one left behind by a rename fails rather than lingers.

The Go extraction does not group yet, so its requests are matched one by one and one no service routes lands outside without failing; a record written by another extractor — a frontend's — may group.

## The suite's record

The generated harness traces everything that crosses the service's edge during the suite: the calls the suite sends to its server, the calls the service makes to what a scenario replaced, the events it publishes and consumes, and the commands a step runs. A godog suite calls

```go
func initialize(sc *godog.ScenarioContext) {
	harness.Steps(sc)
	// …
}
```

so that a case is known by its file as well as its title, and only its `When` counts as its input — a `Given` that calls the service sets up, a `Then` checks. Without it every call is an input.

`harness.Main` rewrites `tests/flows.yaml` from the trace after every whole run of the suite, a failing one included: it records what the run saw, and the passing run after it records that. A narrowed run — `-run`, `-skip`, `-godog.tags`, `-godog.paths` — saw part of the service and writes nothing.

The file lists every input, and under each its **branches**: the cases that, having received it, sent the same messages on in the same order, or were refused the same way. A refusal is named by what a case asserts about it — `NotFound contract_not_found`, `HTTP 403 forbidden` — not by its message, which carries ids. A block sent again straight after itself is one pass of a loop, so the number of items a case had does not split its branch; a message sent again after others is a step of its own. What goroutines started side by side sent — a `wg.Go` in a loop, an errgroup — begins in an order of chance, so it is written as a `together`: what each goroutine sent, in its order, with what it started in turn as a `together` of its own, the same sequence written once and the sequences in the order of their spelling. A case in two branches — a scenario that received the input twice by different paths — is two cases.

A branch also records the fields of what it sent, by message, under `sent`. The input records under `needs`, by message it sends, the fields that split its answered branches exactly: carried in every case of the branches sending the message, in no case of the others. Anything weaker is the fixtures' habits — a `comment` most cases fill, a unit most cases name while a promo is redeemed in one of them — and would make a need of it. A refusal is left out, since any body can be refused. Values are never compared: two suites' fixtures share field names through the contract, not values.

## The project's flows

```
go tool specrig-flows <root> <index.yaml>
```

reads the records of every service below `root`, whatever its stack, as one system, and writes the index of its flows and their pages beside it. It is specrig-go's command, not the adapter's: a waffle module takes it as a tool with `go get -tool github.com/specrig/specrig-go/cmd/specrig-flows`, and a project without Go runs [the released binary](../../README.md#a-projects-flows). What it joins services by, what the index holds and when the run fails are the protocol's [system.md](https://github.com/specrig/protocol/blob/main/system.md). A monorepo keeps the index in its own directory — `.docs/flows/` — and runs it from its root; the index is the project's, not a service's.

## What is not there

- **A party outside waffle.** A service with no records is not in the set: an RPC only it calls is "served, nobody calls", and an HTTP request to it leaves the system — both true of the records, which is all the check reads. A link is never declared by hand, in config or in code — a declared link is one more thing to forget — except a client's host the set cannot tell, above, which the check fails without.
- **Outgoing HTTP through a transport of the adapter's own.** A request is traced where the harness stands in for its neighbour, which takes the transport from the container ([An HTTP neighbour](harness.md#an-http-neighbour)); a client that builds its own transport is seen only where the code's record names its requests.
- **Requests of a library in the code's record.** An SDK or a bare `net/http` over the container's transport is traced like any client, so `flows.yaml` has what the cases make it send; `surface.yaml` knows only `github.com/ribora/http/client`, and a request of such a library no case sends is in neither.
- **Paths no case takes.** A branch in the code that no case reaches is in neither record. `specrig-cells --coverage` asks about it, from [the suite's coverage](https://github.com/specrig/protocol/blob/main/cells.md#the-code-no-case-ran), and `specrig-cells --breaks` about [a condition the cases run and do not check](https://github.com/specrig/protocol/blob/main/cells.md#the-breaks-no-case-noticed).
