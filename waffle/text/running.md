## Running

`go test ./...` runs the suite with the Go on this machine, and starts the
resources it needs in Docker. `go generate ./...` rewrites
`tests/internal/harness/harness_gen.go` from the container, and
`go tool specrig surface` rewrites `tests/surface.yaml` from the code. A project that rewrites them in CI and
then runs `git diff --exit-code` sees one that fell behind as a diff.

`go test ./tests/... -run '/(<title>|<title>)'` runs the cases with those titles, or with
those words in them.

`go test ./tests/... -count=1 -coverpkg=./... -coverprofile=<file>` records what the
cases run of the service's code, for `specrig-cells --coverage <file> .`; the file stays out
of the repository.

`tests/flows.yaml` is what the cases make the service send: every `When` step's call
is an input, and what left the service after it is what it sent.
