package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// An exchange is a request and the status that answers it. Its headers come in pairs of a name and a value.
type exchange struct {
	method, path, body string
	status             int
	headers            []string
}

func calendarObject(uid, component, stamp, lines string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//david//test//EN\r\nBEGIN:" + component + "\r\nUID:" + uid +
		"\r\nDTSTAMP:" + stamp + "\r\n" + lines + "END:" + component + "\r\nEND:VCALENDAR\r\n"
}

func document(name, content string) string {
	return "<" + name + ` xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:A="urn:ietf:params:xml:ns:carddav" xmlns:I="http://apple.com/ns/ical/"` + ">" + content + "</" + name + ">"
}

// calendarExchanges are the requests of the calendar and address book homes, in the order that makes each status.
func calendarExchanges() []exchange {
	propfindBody := document("D:propfind", "<D:prop><D:displayname/><D:resourcetype/><D:getetag/><D:sync-token/><C:calendar-data/><A:address-data/><D:unknown/></D:prop>")
	update := document("D:propertyupdate", "<D:set><D:prop><D:displayname>Work</D:displayname><C:calendar-description>d</C:calendar-description><I:calendar-color>#ff0000</I:calendar-color><D:getetag>x</D:getetag></D:prop></D:set><D:remove><D:prop><C:calendar-description/></D:prop></D:remove>")
	query := func(filter string) string {
		return document("C:calendar-query", `<D:prop><D:getetag/></D:prop><C:filter><C:comp-filter name="VCALENDAR">`+filter+`</C:comp-filter></C:filter>`)
	}
	syncRequest := func(content string) string {
		return document("D:sync-collection", content+"<D:prop><D:getetag/></D:prop>")
	}
	meeting := calendarObject("one", "VEVENT", "20260101T000000Z", "DTSTART;TZID=America/Chicago:20260301T090000\r\nDTEND;TZID=America/Chicago:20260301T100000\r\nRRULE:FREQ=WEEKLY;BYDAY=SU;COUNT=20\r\nSUMMARY:meet\r\n")
	return []exchange{
		{"OPTIONS", "/", "", 200, nil}, {"PATCH", "/", "", 405, nil},
		{"GET", "/.well-known/caldav", "", 301, nil}, {"GET", "/.well-known/carddav", "", 301, nil},
		{"GET", "/unknown", "", 404, nil}, {"GET", "/calendars/.hidden/", "", 404, nil}, {"GET", "/calendars/", "", 405, nil},
		{"PROPFIND", "/", "", 207, nil}, {"PROPFIND", "/principal/", propfindBody, 207, []string{"Depth", "0"}},
		{"PROPFIND", "/calendars/", "", 207, nil}, {"PROPFIND", "/calendars/", "<", 400, nil},
		{"MKCALENDAR", "/calendars/work/", document("C:mkcalendar", `<D:set><D:prop><D:displayname>W</D:displayname><C:supported-calendar-component-set><C:comp name="VEVENT"/><C:comp name="VTODO"/></C:supported-calendar-component-set></D:prop></D:set>`), 201, nil},
		{"MKCALENDAR", "/calendars/bad/", document("C:mkcalendar", `<D:set><D:prop><C:supported-calendar-component-set><C:comp name="VCARD"/></C:supported-calendar-component-set></D:prop></D:set>`), 403, nil},
		{"MKCALENDAR", "/calendars/work/", "", 405, nil}, {"MKCALENDAR", "/addressbooks/x/", "", 403, nil},
		{"MKCOL", "/calendars/work/one.ics", "", 403, nil}, {"MKCOL", "/calendars/x/", "<", 400, nil},
		{"MKCOL", "/calendars/other/", "", 201, nil}, {"MKCOL", "/addressbooks/people/", "", 201, nil},
		{"PUT", "/calendars/work/", meeting, 405, nil}, {"PUT", "/calendars/absent/a.ics", meeting, 409, nil},
		{"PUT", "/calendars/work/one.ics", meeting, 201, []string{"If-None-Match", "*"}},
		{"PUT", "/calendars/work/one.ics", meeting, 412, []string{"If-None-Match", "*"}},
		{"PUT", "/calendars/work/one.ics", meeting, 204, []string{"If-Match", "*"}},
		{"PUT", "/calendars/work/bad.ics", "BEGIN:VCALENDAR\r\n", 400, nil},
		{"PUT", "/calendars/work/empty.ics", "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n", 400, nil},
		{"PUT", "/calendars/work/nouid.ics", "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n", 400, nil},
		{"PUT", "/calendars/work/note.ics", calendarObject("n", "VJOURNAL", "20260101T000000Z", ""), 403, nil},
		{"PUT", "/calendars/other/note.ics", calendarObject("n", "VJOURNAL", "20260101T000000Z", ""), 201, nil},
		{"PUT", "/calendars/work/todo.ics", calendarObject("t", "VTODO", "20260101T000000Z", "DUE:20260310T170000Z\r\nSUMMARY:pay\r\n"), 201, nil},
		{"PUT", "/calendars/work/big.ics", strings.Repeat("x", 11<<20), 413, nil},
		{"PUT", "/addressbooks/people/ada.vcf", "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:ada\r\nFN:Ada Lovelace\r\nEMAIL;TYPE=work:ada@example.org\r\nEND:VCARD\r\n", 201, nil},
		{"PUT", "/addressbooks/people/bad.vcf", meeting, 400, nil},
		{"GET", "/calendars/work/one.ics", "", 200, nil}, {"HEAD", "/addressbooks/people/ada.vcf", "", 200, nil},
		{"GET", "/calendars/work/absent.ics", "", 404, nil}, {"GET", "/calendars/work/", "", 405, nil},
		{"PROPFIND", "/calendars/work/", propfindBody, 207, nil}, {"PROPFIND", "/calendars/work/one.ics", "", 207, nil},
		{"PROPFIND", "/addressbooks/people/", "", 207, nil}, {"PROPFIND", "/calendars/absent/", "", 404, nil},
		{"PROPPATCH", "/calendars/work/", update, 207, nil}, {"PROPPATCH", "/calendars/", update, 403, nil},
		{"PROPPATCH", "/calendars/absent/", update, 404, nil},
		{"REPORT", "/calendars/work/", "", 400, nil}, {"REPORT", "/calendars/work/", document("D:other", ""), 403, nil},
		{"REPORT", "/calendars/work/", query(""), 207, nil},
		{"REPORT", "/calendars/work/", query(`<C:comp-filter name="VEVENT"><C:time-range start="20260308T000000Z" end="20260401T000000Z"/></C:comp-filter>`), 207, nil},
		{"REPORT", "/calendars/work/", query(`<C:comp-filter name="VTODO"><C:prop-filter name="SUMMARY"><C:text-match collation="i;ascii-casemap">PAY</C:text-match></C:prop-filter><C:prop-filter name="DUE"><C:time-range start="20260301T000000Z"/></C:prop-filter></C:comp-filter>`), 207, nil},
		{"REPORT", "/calendars/work/", query(`<C:comp-filter name="VEVENT"><C:time-range start="never"/></C:comp-filter>`), 400, nil},
		{"REPORT", "/calendars/", query(""), 403, nil}, {"REPORT", "/calendars/absent/", query(""), 404, nil},
		{"REPORT", "/addressbooks/people/", document("A:addressbook-query", `<A:filter test="allof"><A:prop-filter name="FN" test="anyof"><A:text-match match-type="starts-with">ada</A:text-match><A:param-filter name="TYPE"><A:is-not-defined/></A:param-filter></A:prop-filter><A:prop-filter name="EMAIL"><A:param-filter name="TYPE"><A:text-match negate-condition="yes">home</A:text-match></A:param-filter></A:prop-filter></A:filter>`), 207, nil},
		{"REPORT", "/calendars/work/", document("C:calendar-multiget", "<D:prop><C:calendar-data/></D:prop><D:href>/calendars/work/one.ics</D:href><D:href>/calendars/work/absent.ics</D:href><D:href>/calendars/</D:href><D:href>:</D:href>"), 207, nil},
		{"REPORT", "/calendars/work/", syncRequest(""), 207, nil},
		{"REPORT", "/calendars/work/", syncRequest("<D:sync-token>urn:david:sync:1</D:sync-token><D:limit><D:nresults>1</D:nresults></D:limit>"), 207, nil},
		{"REPORT", "/calendars/work/", syncRequest("<D:limit><D:nresults>0</D:nresults></D:limit>"), 400, nil},
		{"REPORT", "/calendars/work/", syncRequest("<D:sync-token>elsewhere</D:sync-token>"), 403, nil},
		{"REPORT", "/calendars/", syncRequest(""), 403, nil},
		{"COPY", "/calendars/work/one.ics", "", 201, []string{"Destination", "/calendars/work/two.ics"}},
		{"COPY", "/calendars/work/one.ics", "", 412, []string{"Destination", "/calendars/work/two.ics", "Overwrite", "F"}},
		{"COPY", "/calendars/work/one.ics", "", 204, []string{"Destination", "/calendars/work/two.ics"}},
		{"COPY", "/calendars/work/one.ics", "", 409, []string{"Destination", "/calendars/absent/two.ics"}},
		{"COPY", "/calendars/work/one.ics", "", 403, []string{"Destination", "/addressbooks/people/x.ics"}},
		{"COPY", "/calendars/work/absent.ics", "", 404, []string{"Destination", "/calendars/work/x.ics"}},
		{"COPY", "/calendars/other/note.ics", "", 403, []string{"Destination", "/calendars/work/note.ics"}},
		{"MOVE", "/calendars/work/two.ics", "", 201, []string{"Destination", "/calendars/other/two.ics"}},
		{"DELETE", "/calendars/work/one.ics", "", 412, []string{"If-Match", `"no"`}},
		{"DELETE", "/calendars/work/one.ics", "", 204, nil}, {"DELETE", "/calendars/work/one.ics", "", 404, nil},
		{"DELETE", "/calendars/", "", 403, nil}, {"DELETE", "/calendars/other/", "", 204, nil},
		{"DELETE", "/calendars/other/", "", 404, nil},
	}
}

// fileExchanges are the requests of the files tree. large is the content of a file that takes many reads and writes.
func fileExchanges(large string) []exchange {
	return []exchange{
		{"OPTIONS", "/files", "", 200, nil}, {"PATCH", "/files/", "", 405, nil}, {"GET", "/files/..%2f..", "", 404, nil},
		{"MKCOL", "/files/d/", "", 201, nil}, {"MKCOL", "/files/d/", "", 405, nil}, {"MKCOL", "/files/no/d/", "", 409, nil},
		{"MKCOL", "/files/e/", "body", 415, nil},
		{"PUT", "/files/d/large.bin", large, 201, nil}, {"PUT", "/files/d/large.bin", large, 204, nil},
		{"PUT", "/files/d/page.html", "<p>x</p>", 201, nil}, {"PUT", "/files/d/plain", "", 201, nil},
		{"PUT", "/files/d/large.bin", "x", 412, []string{"If-None-Match", "*"}},
		{"PUT", "/files/d/", "x", 405, nil}, {"PUT", "/files/no/x", "x", 409, nil}, {"PUT", "/files/d/plain/x", "x", 500, nil},
		{"PUT", "/files/" + strings.Repeat("n", 300), "x", 500, nil},
		{"GET", "/files/d/large.bin", "", 200, nil}, {"HEAD", "/files/d/large.bin", "", 200, nil},
		{"GET", "/files/d/large.bin", "", 206, []string{"Range", "bytes=100-199"}},
		{"GET", "/files/d/large.bin", "", 206, []string{"Range", "bytes=0-1,5000000-5000009"}},
		{"GET", "/files/d/large.bin", "", 416, []string{"Range", "bytes=999999999-"}},
		{"GET", "/files/d/large.bin", "", 304, []string{"If-Modified-Since", "Fri, 01 Jan 2100 00:00:00 GMT"}},
		{"GET", "/files/d/plain", "", 200, nil}, {"GET", "/files/d/", "", 405, nil}, {"GET", "/files/absent", "", 404, nil},
		{"PROPFIND", "/files/", "", 207, []string{"Depth", "1"}}, {"PROPFIND", "/files/d/", "", 207, []string{"Depth", "1"}},
		{"PROPFIND", "/files/d/plain", document("D:propfind", "<D:prop><D:getetag/><D:unknown/></D:prop>"), 207, []string{"Depth", "0"}},
		{"PROPFIND", "/files/", "", 403, nil}, {"PROPFIND", "/files/", "<", 400, []string{"Depth", "0"}},
		{"PROPFIND", "/files/absent", "", 404, []string{"Depth", "0"}},
		{"COPY", "/files/d/", "", 201, []string{"Destination", "/files/copy"}},
		{"COPY", "/files/d/", "", 204, []string{"Destination", "/files/copy"}},
		{"COPY", "/files/d/plain", "", 412, []string{"Destination", "/files/copy", "Overwrite", "F"}},
		{"COPY", "/files/d/plain", "", 409, []string{"Destination", "/files/no/x"}},
		{"COPY", "/files/d/plain", "", 403, []string{"Destination", "/calendars/x"}},
		{"COPY", "/files/absent", "", 404, []string{"Destination", "/files/x"}},
		{"MOVE", "/files/copy/", "", 201, []string{"Destination", "/files/moved"}},
		{"DELETE", "/files/", "", 403, nil}, {"DELETE", "/files/absent", "", 404, nil},
		{"DELETE", "/files/d/plain", "", 412, []string{"If-Match", `"no"`}},
		{"DELETE", "/files/d/plain", "", 204, nil}, {"DELETE", "/files/moved/", "", 204, nil},
	}
}

// faultEvent is the event of each collection whose modes deny the server's user a read or a write.
var faultEvent = calendarObject("f", "VEVENT", "20260101T000000Z", "DTSTART:20260101T000000Z\r\n")

// faultExchanges meet files whose modes deny the server's user a read or a write, which the test arranges under data.
func faultExchanges() []exchange {
	return []exchange{
		{"GET", "/calendars/unreadable/a.ics", "", 500, nil}, {"PUT", "/calendars/unreadable/b.ics", faultEvent, 409, nil},
		{"PROPFIND", "/calendars/unreadable/", "", 500, nil}, {"PROPFIND", "/calendars/", "", 500, nil},
		{"REPORT", "/calendars/unreadable/", document("C:calendar-query", "<D:prop><D:getetag/></D:prop>"), 500, nil}, {"REPORT", "/calendars/unreadable/", document("D:sync-collection", "<D:prop><D:getetag/></D:prop>"), 403, nil},
		{"REPORT", "/calendars/unreadable/", document("C:calendar-multiget", "<D:href>/calendars/unreadable/a.ics</D:href>"), 500, nil}, {"DELETE", "/calendars/unreadable/", "", 500, nil},
		{"PUT", "/calendars/read-only/b.ics", faultEvent, 500, nil}, {"DELETE", "/calendars/read-only/a.ics", "", 500, nil},
		{"PROPPATCH", "/calendars/read-only/", document("D:propertyupdate", "<D:set><D:prop><D:displayname>x</D:displayname></D:prop></D:set>"), 500, nil},
		{"DELETE", "/calendars/read-only/", "", 500, nil}, {"MKCOL", "/addressbooks/new/", "", 405, nil},
		{"PUT", "/files/read-only/b", "x", 500, nil}, {"MKCOL", "/files/read-only/d/", "", 500, nil},
		{"DELETE", "/files/read-only/a", "", 500, nil}, {"GET", "/files/unreadable", "", 500, nil},
		{"PROPFIND", "/files/unsearchable/", "", 500, []string{"Depth", "1"}},
		{"COPY", "/files/unsearchable/", "", 500, []string{"Destination", "/files/x"}},
		{"MOVE", "/files/read-only/a", "", 500, []string{"Destination", "/files/y"}},
	}
}

// arrangeFaults writes the collections and files of faultExchanges and returns a function that restores their modes.
func arrangeFaults(data string) (func(), error) {
	state := `{"Changes":{}}`
	if err := write(data, map[string]string{
		"calendars/unreadable/.david.json": state, "calendars/unreadable/a.ics": faultEvent,
		"calendars/read-only/.david.json": state, "calendars/read-only/a.ics": faultEvent,
		"files/read-only/a": "a", "files/unreadable": "l", "files/unsearchable/a": "a",
	}); err != nil {
		return nil, err
	}
	// The files of a directory come before it, so their modes change while it can be searched.
	denied := []struct {
		name string
		mode os.FileMode
	}{
		{"calendars/unreadable/a.ics", 0}, {"calendars/unreadable/.david.json", 0}, {"calendars/unreadable", 0o100}, {"calendars/read-only", 0o500},
		{"addressbooks", 0o500}, {"files/read-only", 0o500}, {"files/unreadable", 0}, {"files/unsearchable", 0},
	}
	for _, entry := range denied {
		if err := os.Chmod(filepath.Join(data, entry.name), entry.mode); err != nil {
			return nil, err
		}
	}
	return func() {
		for _, entry := range slices.Backward(denied) {
			os.Chmod(filepath.Join(data, entry.name), 0o700)
		}
	}, nil
}

// send makes the exchange's request on the client and reports an answer with another status.
func send(client *http.Client, user string, sent exchange) error {
	request, err := http.NewRequest(sent.method, "http://david"+sent.path, strings.NewReader(sent.body))
	if err != nil {
		return err
	}
	request.SetBasicAuth(user, password)
	for index := 0; index+1 < len(sent.headers); index += 2 {
		request.Header.Set(sent.headers[index], sent.headers[index+1])
	}
	response, err := client.Do(request)
	// The server answers an upload that it refuses before it reads the body, which can end the connection first.
	if err != nil {
		if len(sent.body) > 1<<20 && sent.status >= 400 {
			return nil
		}
		return err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		return err
	}
	if response.StatusCode != sent.status {
		return fmt.Errorf("%s %.80s answered %d, expected %d", sent.method, sent.path, response.StatusCode, sent.status)
	}
	return nil
}

// sendAbandonedConnections makes the connections of clients that leave early, stall, send garbage, or come all at once.
func sendAbandonedConnections(network, address string, client *http.Client) error {
	credentials := &http.Request{Header: http.Header{}}
	credentials.SetBasicAuth("tester", password)
	authorization := "Authorization: " + credentials.Header.Get("Authorization") + "\r\n"
	for _, raw := range []string{
		"",
		"garbage\r\n\r\n",
		"GET / HTTP/1.1\r\nHost: david\r\nX: " + strings.Repeat("x", 2<<20) + "\r\n\r\n",
		"PUT /files/cut HTTP/1.1\r\nHost: david\r\n" + authorization + "Content-Length: 1000000\r\n\r\nshort",
		"PUT /files/chunked HTTP/1.1\r\nHost: david\r\n" + authorization + "Transfer-Encoding: chunked\r\nExpect: 100-continue\r\n\r\n5\r\nhello\r\n0\r\n\r\n",
		"GET /files/d/large.bin HTTP/1.1\r\nHost: david\r\n" + authorization + "\r\n",
		"OPTIONS / HTTP/1.1\r\nHost: david\r\n" + authorization + "\r\nOPTIONS / HTTP/1.1\r\nHost: david\r\n" + authorization + "Connection: close\r\n\r\n",
	} {
		connection, err := net.Dial(network, address)
		if err != nil {
			return err
		}
		connection.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(connection, raw)
		// The client reads the start of the answer and leaves, with the rest of a large one still unsent.
		bufio.NewReader(connection).ReadString('\n')
		connection.Close()
	}
	var sending sync.WaitGroup
	failures := make(chan error, 64)
	for number := range 64 {
		sending.Add(1)
		go func() {
			defer sending.Done()
			path := fmt.Sprintf("/files/d/many%d", number)
			for _, sent := range []exchange{{"PUT", path, strings.Repeat("c", 1<<20), 201, nil}, {"GET", path, "", 200, nil}, {"PROPFIND", "/principal/", "", 207, nil}} {
				if err := send(client, "tester", sent); err != nil {
					failures <- err
					return
				}
			}
		}()
	}
	sending.Wait()
	close(failures)
	return <-failures
}

// refusedStarts runs david with each set of arguments that ends it before it serves.
func refusedStarts(david, work, hashFile string, taken net.Listener) error {
	if err := write(work, map[string]string{"bad-hash": "not a hash"}); err != nil {
		return err
	}
	regular, err := os.Open(hashFile)
	if err != nil {
		return err
	}
	defer regular.Close()
	common := []string{"-data-directory", work + "/data", "-user", "tester", "-password-hash"}
	for _, arguments := range [][]string{
		{"-help"},
		{"-listen", "127.0.0.1:0"},
		append(common, work+"/absent"),
		append(common, work+"/bad-hash"),
		append(common, hashFile, "-listen", "fd/x"),
		append(common, hashFile, "-listen", "fd/3"),
		append(common, hashFile, "-listen", "fd/99"),
		append(common, hashFile, "-listen", taken.Addr().String()),
		append(common, hashFile, "-listen", "no.such.host.invalid:http"),
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		refused := exec.CommandContext(ctx, david, arguments...)
		refused.ExtraFiles = []*os.File{regular}
		output, err := refused.CombinedOutput()
		served := ctx.Err() != nil
		cancel()
		if served {
			return fmt.Errorf("david %v served: %s", arguments, output)
		}
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return err
		}
	}
	return nil
}

// serveInherited starts david on a socket that it inherits, with at most openFiles descriptors.
func serveInherited(david, work, network, address string, openFiles int) (*exec.Cmd, *bytes.Buffer, string, error) {
	listener, err := net.Listen(network, address)
	if err != nil {
		return nil, nil, "", err
	}
	defer listener.Close()
	if unix, isUnix := listener.(*net.UnixListener); isUnix {
		unix.SetUnlinkOnClose(false)
	}
	passed, err := listener.(interface{ File() (*os.File, error) }).File()
	if err != nil {
		return nil, nil, "", err
	}
	defer passed.Close()
	server := exec.Command("sh", "-c", fmt.Sprintf(`ulimit -n %d && exec "$0" "$@"`, openFiles),
		david, "-listen", "fd/3", "-data-directory", work+"/data", "-user", "tester", "-password-hash", work+"/hash")
	printed := new(bytes.Buffer)
	server.ExtraFiles, server.Stderr = []*os.File{passed}, printed
	return server, printed, listener.Addr().String(), server.Start()
}

func clientOf(network, address string) *http.Client {
	return &http.Client{
		Timeout:       2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}},
	}
}

// everyRequest sends david each kind of request, over each kind of socket, so that the server runs every path it has.
func everyRequest(david, work string) error {
	hash, err := hashAtTerminal(david, password)
	if err != nil {
		return err
	}
	if err := write(work, map[string]string{"hash": string(hash)}); err != nil {
		return err
	}
	data := work + "/data"
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer taken.Close()
	if err := refusedStarts(david, work, work+"/hash", taken); err != nil {
		return err
	}
	for _, socket := range []struct{ network, address string }{{"tcp", "127.0.0.1:0"}, {"unix", work + "/socket"}} {
		if err := os.RemoveAll(data); err != nil {
			return err
		}
		server, printed, address, err := serveInherited(david, work, socket.network, socket.address, 1024)
		if err != nil {
			return err
		}
		client := clientOf(socket.network, address)
		err = func() error {
			for _, user := range []string{"", "other"} {
				if err := send(client, user, exchange{"GET", "/", "", 401, nil}); err != nil {
					return err
				}
			}
			for _, sent := range append(calendarExchanges(), fileExchanges(strings.Repeat("0123456789abcdef", 4<<20))...) {
				if err := send(client, "tester", sent); err != nil {
					return err
				}
			}
			if err := sendAbandonedConnections(socket.network, address, client); err != nil {
				return err
			}
			restore, err := arrangeFaults(data)
			if err != nil {
				return err
			}
			defer restore()
			for _, sent := range faultExchanges() {
				if err := send(client, "tester", sent); err != nil {
					return err
				}
			}
			return nil
		}()
		client.CloseIdleConnections()
		// The quit signal makes a Go program print its goroutines and exit, which is its crash path.
		server.Process.Signal(syscall.SIGQUIT)
		server.Wait()
		if err != nil {
			return fmt.Errorf("%s: %w\n%.4000s", socket.network, err, printed)
		}
	}
	return exhaustDescriptors(david, work)
}

// exhaustDescriptors gives david fewer descriptors than its clients need, so that accepting a connection fails.
func exhaustDescriptors(david, work string) error {
	server, printed, address, err := serveInherited(david, work, "tcp", "127.0.0.1:0", 12)
	if err != nil {
		return err
	}
	var connections []net.Conn
	for range 20 {
		connection, err := net.Dial("tcp", address)
		if err != nil {
			return err
		}
		connections = append(connections, connection)
	}
	time.Sleep(time.Second)
	for _, connection := range connections {
		connection.Close()
	}
	client := clientOf("tcp", address)
	err = send(client, "tester", exchange{"OPTIONS", "/", "", 200, nil})
	client.CloseIdleConnections()
	server.Process.Signal(syscall.SIGTERM)
	server.Wait()
	if err != nil {
		return fmt.Errorf("descriptors: %w\n%.4000s", err, printed)
	}
	return nil
}
