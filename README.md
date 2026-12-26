# DAVid

<p><img src="docs/logo.svg" alt="The logo shows the Go gopher holding a folder with a calendar, a contact card, and a file." height="220"></p>

<sub>[Renée French](https://reneefrench.blogspot.com/) designed the Go gopher, and [Takuya Ueda](https://github.com/golang-samples/gopher-vector) vectorized it ([CC BY 3.0](https://creativecommons.org/licenses/by/3.0/)). I moved its paws and added the folder.</sub>

DAVid is a CalDAV, CardDAV, and WebDAV server for one user, written in Go. The name stands for "dav individual daemon".

## Quickstart

You need Go and a checkout of this repository.

1. Build the binary with Go's defaults (see [Builds](docs/builds.md) for the build with the newest modules):
   ```
   go build -o david .
   ```
2. Run `david hash`, type a password at its prompt, which hides the typed characters, and press Enter:
   ```
   ./david hash > password-hash
   ```
3. Start the server with a data directory and a user name (see [Running](docs/running.md)):
   ```
   ./david -data-directory data -user me -password-hash password-hash
   ```
4. In another terminal, ask for the principal, and type the password when curl asks. The answer is a multistatus that names `/principal/`. A CalDAV or CardDAV client takes the same address, user name, and password (see [Protocol](docs/protocol.md)):
   ```
   curl --user me --request PROPFIND --header 'Depth: 0' http://127.0.0.1:5232/principal/
   ```

## Documentation

- [Running](docs/running.md) covers the password hash, the flags, and the address or inherited socket that DAVid serves.
- [Protocol](docs/protocol.md) lists the paths, methods, and reports that DAVid serves.
- [Files](docs/files.md) covers the WebDAV tree of ordinary files under `/files/`.
- [Readers](docs/readers.md) states the iCalendar and vCard forms, times, and durations that DAVid reads and refuses.
- [Recurrence](docs/recurrence.md) states the occurrences that DAVid gives a recurring component and the limit of a rule's expansion.
- [Storage](docs/storage.md) describes the files that DAVid keeps under the data directory.
- [Builds](docs/builds.md) covers the Go release, the modules, and the checks.
- [Tests](docs/tests.md) covers the Go tests, the implementations they compare DAVid with, and the four client tests.
