// Command check runs every check of this repository, from its root, as root on a throwaway Fedora instance with the
// newest stable Go on PATH. The checks run as nobody on a copy of the checkout.
package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

func unprivilegedChecks(work string) error {
	repository := filepath.Join(work, "repository")
	for _, arguments := range [][]string{
		{"get", "-u", "-t", "./..."},
		{"mod", "tidy"},
		{"build", "-o", work + "/david", "."},
		{"build", "-o", work + "/client-tests", "./client-tests"},
	} {
		if err := run(os.Stdout, repository, nil, "go", arguments...); err != nil {
			return err
		}
	}
	return inParallel([]check{
		{"static_checks", func(log io.Writer) error {
			if err := gofmt(log, repository); err != nil {
				return err
			}
			if err := run(log, repository, nil, "go", "vet", "./..."); err != nil {
				return err
			}
			outside, err := capturedOutput(log, repository, nil, "go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{$.ImportPath}}{{end}}{{end}}", ".")
			if err != nil {
				return err
			}
			if outside != "" {
				return errors.New("These packages come from outside the standard library: " + outside)
			}
			return run(log, repository, nil, "go", "run", "golang.org/x/vuln/cmd/govulncheck@latest", "./...")
		}},
		{"go test ./...", func(log io.Writer) error { return run(log, repository, nil, "go", "test", "./...") }},
		{"client-tests python-caldav", func(log io.Writer) error {
			return run(log, repository, nil, work+"/client-tests", "python-caldav", work+"/david")
		}},
		{"client-tests every-request", func(log io.Writer) error {
			return run(log, repository, nil, work+"/client-tests", "every-request", work+"/david")
		}},
		{"cross_builds", func(log io.Writer) error {
			for _, architecture := range architectures {
				if err := run(log, repository, []string{"GOARCH=" + architecture}, "go", "build", "-o", work+"/david-linux-"+architecture, "."); err != nil {
					return err
				}
			}
			return nil
		}},
	})
}

func main() {
	exitOnFailure(func() error {
		if len(os.Args) == 3 && os.Args[1] == "-unprivileged" {
			return unprivilegedChecks(os.Args[2])
		}
		// The check ignores its arguments, among them the checkout of confined that each repository's check receives.
		work, err := workDirectory(map[string]string{"repository": "."})
		if work != "" {
			defer os.RemoveAll(work)
		}
		if err != nil {
			return err
		}
		return runUnprivileged(work, "-unprivileged", work)
	})
}
