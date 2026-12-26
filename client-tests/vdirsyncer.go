package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// yesAnswers answers "y" to each question for as long as the reader takes answers.
type yesAnswers struct{}

func (yesAnswers) Read(buffer []byte) (int, error) {
	for i := range buffer {
		buffer[i] = "y\n"[i%2]
	}
	return len(buffer) &^ 1, nil
}

func event(identifier, summary string) string {
	return calendarObject(identifier, "VEVENT", "20260105T090000Z", "DTSTART:20260105T090000Z\r\nDTEND:20260105T100000Z\r\nSUMMARY:"+summary+"\r\n")
}

// vdirsyncer syncs a calendar and an address book between a directory and david, and fails unless each side receives
// the other's changes.
func vdirsyncer(david, work string) error {
	if err := makeDirectories(work, "data", "status", "calendars/work", "addressbooks/people"); err != nil {
		return err
	}
	stop, err := serve(david, work, vdirsyncerPort)
	if err != nil {
		return err
	}
	defer stop()
	files := map[string]string{"calendars/work/local.ics": event("local", "from the client")}
	for number := 1; number <= 2; number++ {
		files[fmt.Sprintf("addressbooks/people/card-%d.vcf", number)] = fmt.Sprintf(
			"BEGIN:VCARD\r\nVERSION:3.0\r\nUID:card-%[1]d\r\nFN:Person %[1]d\r\nN:Person;%[1]d;;;\r\nEND:VCARD\r\n", number)
	}
	configuration := fmt.Sprintf("[general]\nstatus_path = \"%s/status\"\n", work)
	for _, pair := range [][3]string{{"calendars", "caldav", ".ics"}, {"addressbooks", "carddav", ".vcf"}} {
		name, storage, extension := pair[0], pair[1], pair[2]
		configuration += fmt.Sprintf("[pair %[1]s]\na = \"%[1]s_local\"\nb = \"%[1]s_remote\"\ncollections = [\"from a\", \"from b\"]\n", name)
		configuration += fmt.Sprintf("[storage %[1]s_local]\ntype = \"filesystem\"\npath = \"%[2]s/%[1]s\"\nfileext = \"%[3]s\"\n", name, work, extension)
		configuration += fmt.Sprintf("[storage %s_remote]\ntype = \"%s\"\nurl = \"http://127.0.0.1:%s/\"\nusername = \"tester\"\npassword = \"%s\"\n",
			name, storage, vdirsyncerPort, password)
	}
	files["config"] = configuration
	if err := write(work, files); err != nil {
		return err
	}
	synchronize := func() error { return run("", nil, nil, "vdirsyncer", "-c", work+"/config", "sync") }

	// vdirsyncer asks before it creates each collection that the server lacks.
	if err := run("", nil, yesAnswers{}, "vdirsyncer", "-c", work+"/config", "discover"); err != nil {
		return err
	}
	if err := synchronize(); err != nil {
		return err
	}
	if err := regularFiles(work+"/data/calendars/work/local.ics", work+"/data/addressbooks/people/card-1.vcf"); err != nil {
		return err
	}

	request, err := http.NewRequest(http.MethodPut, "http://127.0.0.1:"+vdirsyncerPort+"/calendars/work/server.ics", strings.NewReader(event("server", "from the server")))
	if err != nil {
		return err
	}
	request.SetBasicAuth("tester", password)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	if response.StatusCode >= 400 {
		return errors.New("the upload of server.ics got " + response.Status)
	}
	if err := write(work, map[string]string{"calendars/work/local.ics": event("local", "edited by the client")}); err != nil {
		return err
	}
	if err := os.Remove(work + "/addressbooks/people/card-1.vcf"); err != nil {
		return err
	}
	if err := synchronize(); err != nil {
		return err
	}
	if err := regularFiles(work + "/calendars/work/server.ics"); err != nil {
		return err
	}
	stored, err := os.ReadFile(work + "/data/calendars/work/local.ics")
	if err != nil {
		return err
	}
	if !bytes.Contains(stored, []byte("edited by the client")) {
		return errors.New("the server lacks the client's edit")
	}
	if err := absent(work + "/data/addressbooks/people/card-1.vcf"); err != nil {
		return err
	}
	if err := regularFiles(work + "/data/addressbooks/people/card-2.vcf"); err != nil {
		return err
	}
	fmt.Println("vdirsyncer synced both directions")
	return nil
}
