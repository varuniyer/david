// Command client-tests runs one test of the david binary that its second argument names against another
// program's client. Its first argument names the test: python-caldav, rclone, vdirsyncer, or every-request.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const password = "client-test-password"

// python-caldav and rclone listen on one port, so their tests run one at a time, and vdirsyncer has its own.
const (
	sharedPort     = "5234"
	vdirsyncerPort = "5233"
)

// Unlike the run of check/shared.go, a separate program's, this run gives its command input and the console.
func run(directory string, env []string, input io.Reader, name string, arguments ...string) error {
	command := exec.Command(name, arguments...)
	command.Dir, command.Env = directory, append(os.Environ(), env...)
	command.Stdin, command.Stdout, command.Stderr = input, os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(command.Args, " "), err)
	}
	return nil
}

func write(directory string, files map[string]string) error {
	for name, content := range files {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func makeDirectories(directory string, names ...string) error {
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(directory, name), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// serve starts david on the loopback port with its data under work/data and returns once it takes connections.
// The returned function ends it.
func serve(david, work, port string) (func(), error) {
	hash, err := hashAtTerminal(david, password)
	if err != nil {
		return nil, err
	}
	if err := write(work, map[string]string{"hash": string(hash)}); err != nil {
		return nil, err
	}
	address := "127.0.0.1:" + port
	server := exec.Command(david, "-listen", address, "-data-directory", work+"/data", "-user", "tester", "-password-hash", work+"/hash")
	server.Stdout, server.Stderr = os.Stdout, os.Stderr
	if err := server.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- server.Wait() }()
	stop := func() {
		server.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			server.Process.Kill()
			<-exited
		}
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		connection, err := net.Dial("tcp", address)
		if err == nil {
			connection.Close()
			return stop, nil
		}
		select {
		case err := <-exited:
			return nil, fmt.Errorf("david ended before it listened: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			stop()
			return nil, err
		}
	}
}

// names returns the names in directory that ls prints.
func names(directory string) (string, error) {
	entries, err := os.ReadDir(directory)
	var visible []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			visible = append(visible, entry.Name())
		}
	}
	return strings.Join(visible, "\n"), err
}

func regularFiles(paths ...string) error {
	for _, path := range paths {
		information, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !information.Mode().IsRegular() {
			return errors.New(path + " is not a regular file")
		}
	}
	return nil
}

func absent(path string) error {
	_, err := os.Stat(path)
	if err == nil {
		return errors.New(path + " exists")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func main() {
	err := func() error {
		tests := map[string]func(david, work string) error{"python-caldav": pythonCaldav, "rclone": rclone, "vdirsyncer": vdirsyncer, "every-request": everyRequest}
		if len(os.Args) != 3 || tests[os.Args[1]] == nil {
			return errors.New("usage: go run ./client-tests python-caldav|rclone|vdirsyncer|every-request <david binary>")
		}
		david, err := filepath.Abs(os.Args[2])
		if err != nil {
			return err
		}
		work, err := os.MkdirTemp("", "david-client-test.")
		if err != nil {
			return err
		}
		defer os.RemoveAll(work)
		return tests[os.Args[1]](david, work)
	}()
	if err != nil {
		fmt.Fprintln(os.Stderr, "client-tests:", err)
		os.Exit(1)
	}
}
