# Builds

The image build of [sealed-Go-Linux](https://github.com/varuniyer/sealed-Go-Linux) runs `go run ./check` as root on a throwaway Fedora instance, with the newest stable Go, and publishes the image only when it passes. The command runs the unit tests and other checks, the `python-caldav` and `every-request` [client tests](tests.md), and builds for arm64 and amd64.

DAVid's binary is built from Go's standard library alone, and the tests alone import other modules. go.mod's `go` line, the one Go version that go.mod holds, is the oldest release whose go command builds DAVid. The [README's quickstart](../README.md) holds the command that builds the binary.

[`check/`](../check/main.go) holds the commands of each check and of the module update that precedes them.
