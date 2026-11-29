package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/event"
)

var base = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

func settled(t *testing.T, s event.JobSettled) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func started(t *testing.T, s event.JobStarted) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

// compose turns one job event into a message, for the printer it is about. ok is
// false when the settings say this kind is not worth a message, or the event is
// not one this module follows. An error is a body that cannot be read.
func compose(s Settings, printer, eventType string, data json.RawMessage) (Message, bool, error) {
	kind, f, err := jobFacts(printer, eventType, data, s.location())
	if err != nil || kind == "" {
		return Message{}, false, err
	}

	m, ok := build(s, kind, f)

	return m, ok, nil
}

func defaults(t *testing.T) Settings {
	t.Helper()

	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`"}`)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestAStartedPrintNamesThePrinterAndTheFile(t *testing.T) {
	m, ok, err := compose(defaults(t), "Core One", event.TypeDeviceJobStarted,
		started(t, event.JobStarted{JobID: "j1", DisplayName: "benchy.bgcode", Path: "/usb/benchy.bgcode", Started: base}))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}

	if m.Title != "Core One: print started" || m.Body != "benchy.bgcode" || m.Priority != 2 {
		t.Errorf("%+v", m)
	}

	if len(m.Tags) != 1 || m.Tags[0] != "arrow_forward" {
		t.Errorf("tags %v, want the rule's", m.Tags)
	}
}

func TestTheFileFallsBackToThePathAndIsLeftOutWhenThereIsNone(t *testing.T) {
	m, _, _ := compose(defaults(t), "MK4", event.TypeDeviceJobStarted, started(t, event.JobStarted{Path: "/usb/dir/part.bgcode"}))
	if m.Body != "part.bgcode" {
		t.Errorf("body %q", m.Body)
	}

	// Nothing to say about the file: the body falls back to the title, because
	// a message with nothing in it is not worth sending.
	m, _, _ = compose(defaults(t), "MK4", event.TypeDeviceJobStarted, started(t, event.JobStarted{}))
	if m.Body != m.Title {
		t.Errorf("body %q, want the title %q", m.Body, m.Title)
	}
}

func TestAFinishedPrintSaysHowLongAndHowMuchFilament(t *testing.T) {
	m, ok, err := compose(defaults(t), "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "benchy.bgcode", Started: base, Ended: base.Add(time.Hour),
		Outcome: event.JobFinished, Progress: 100,
		TimePrintingS: 4980, TimePrintingKnown: true, FilamentUsedMM: 4200, FilamentUsedKnown: true,
	}))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}

	if m.Title != "Core One: print finished" {
		t.Errorf("title %q", m.Title)
	}

	if m.Body != "benchy.bgcode\nPrinted for 1h 23m\n4.2 m of filament" {
		t.Errorf("body %q", m.Body)
	}

	if m.Priority != 3 || len(m.Tags) != 1 || m.Tags[0] != "white_check_mark" {
		t.Errorf("priority %d tags %v, want the rule's", m.Priority, m.Tags)
	}
}

func TestUnknownTimeAndFilamentAreLeftOutNotWrittenAsZero(t *testing.T) {
	cases := []struct {
		data event.JobSettled
		want string
	}{
		{event.JobSettled{DisplayName: "a.gcode", Outcome: event.JobFinished}, "a.gcode"},
		{event.JobSettled{DisplayName: "a.gcode", Outcome: event.JobFinished, TimePrintingS: 90, TimePrintingKnown: true}, "a.gcode\nPrinted for 1m"},
		{event.JobSettled{DisplayName: "a.gcode", Outcome: event.JobFinished, FilamentUsedMM: 850, FilamentUsedKnown: true}, "a.gcode\n850 mm of filament"},
	}

	for _, c := range cases {
		m, _, _ := compose(defaults(t), "MK4", event.TypeDeviceJobSettled, settled(t, c.data))
		if m.Body != c.want {
			t.Errorf("body %q, want %q", m.Body, c.want)
		}
	}
}

func TestAFailedPrintSaysWhereItStoppedAndUsesItsPriority(t *testing.T) {
	m, ok, err := compose(defaults(t), "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "benchy.bgcode", Outcome: event.JobFailed, Progress: 63.4, MachineState: "ERROR",
	}))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}

	if m.Title != "Core One: print failed" || m.Body != "benchy.bgcode\nStopped at 63%" || m.Priority != 4 {
		t.Errorf("%+v", m)
	}
}

func TestAnUnknownEndIsReportedAsAFailureThatSaysWhy(t *testing.T) {
	m, ok, err := compose(defaults(t), "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "x.gcode", Outcome: event.JobUnknown, Progress: 10,
	}))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}

	if m.Title != "Core One: print ended without a result" || m.Priority != 4 {
		t.Errorf("%+v", m)
	}

	if !strings.Contains(m.Body, "Stopped at 10%") {
		t.Errorf("body %q", m.Body)
	}
}

func TestACancelledPrintIsSilentByDefaultAndSentWhenAsked(t *testing.T) {
	data := settled(t, event.JobSettled{DisplayName: "x", Outcome: event.JobCancelled})

	if _, ok, err := compose(defaults(t), "MK4", event.TypeDeviceJobSettled, data); err != nil || ok {
		t.Fatalf("ok=%v err=%v, want skipped", ok, err)
	}

	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`","notify_cancelled":"true"}`)
	if err != nil {
		t.Fatal(err)
	}

	m, ok, err := compose(s, "MK4", event.TypeDeviceJobSettled, data)
	if err != nil || !ok || m.Title != "MK4: print cancelled" {
		t.Fatalf("%+v ok=%v err=%v", m, ok, err)
	}
}

func TestAPrintThatStoppedAtTheStartDoesNotSayItStoppedAtZero(t *testing.T) {
	m, _, _ := compose(defaults(t), "MK4", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "a.gcode", Outcome: event.JobFailed, Progress: 0.2,
	}))

	if m.Body != "a.gcode" {
		t.Errorf("body %q", m.Body)
	}
}

func TestYourOwnTextIsUsed(t *testing.T) {
	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`",
		"title_finished":"Done! {file}","body_finished":"Took {time_printed}\nEnded {ended}\nOn {printer}"}`)
	if err != nil {
		t.Fatal(err)
	}

	m, _, _ := compose(s, "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "a.gcode", Outcome: event.JobFinished, TimePrintingS: 3600, TimePrintingKnown: true, Ended: base,
	}))

	want := "Took 1h\nEnded " + base.Local().Format("15:04") + "\nOn Core One"
	if m.Title != "Done! a.gcode" || m.Body != want {
		t.Errorf("%q / %q, want %q", m.Title, m.Body, want)
	}
}

func TestATitleThatComesOutEmptyFallsBackToTheDefault(t *testing.T) {
	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`","title_started":"{file}"}`)
	if err != nil {
		t.Fatal(err)
	}

	m, _, _ := compose(s, "Core One", event.TypeDeviceJobStarted, started(t, event.JobStarted{}))
	if m.Title != "Core One: print started" {
		t.Errorf("title %q", m.Title)
	}
}

func TestAnUnnamedPrinterAndALongTextAreHandled(t *testing.T) {
	m, _, _ := compose(defaults(t), "", event.TypeDeviceJobStarted, started(t, event.JobStarted{DisplayName: "x"}))
	if m.Title != "Printer: print started" {
		t.Errorf("title %q", m.Title)
	}

	long := strings.Repeat("é", 2000)

	m, _, _ = compose(defaults(t), long, event.TypeDeviceJobStarted, started(t, event.JobStarted{DisplayName: long}))

	if n := len([]rune(m.Title)); n > 250 {
		t.Errorf("title is %d characters, ntfy takes 250", n)
	}

	if n := len([]rune(m.Body)); n > 1024 {
		t.Errorf("body is %d characters, ntfy takes 1024", n)
	}
}

func TestAnEventThatIsNotOursOrNotJSONIsNotSent(t *testing.T) {
	if _, ok, err := compose(defaults(t), "x", "com.prusa.connect.device.arrived", json.RawMessage(`{}`)); ok || err != nil {
		t.Errorf("ok=%v err=%v for a type this module does not follow", ok, err)
	}

	if _, ok, err := compose(defaults(t), "x", event.TypeDeviceJobStarted, json.RawMessage(`not json`)); ok || err == nil {
		t.Errorf("ok=%v err=%v for a body that is not JSON", ok, err)
	}
}

func TestADurationReadsLikeAPerson(t *testing.T) {
	cases := map[int64]string{0: "0s", 45: "45s", 60: "1m", 90: "1m", 3600: "1h", 3660: "1h 1m", 86400 + 3600: "25h"}

	for seconds, want := range cases {
		if got := duration(seconds); got != want {
			t.Errorf("%d s: %q, want %q", seconds, got, want)
		}
	}
}

func TestABodyThatComesOutEmptyFallsBackToTheDefaultBody(t *testing.T) {
	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`","body_finished":"Took {time_printed}"}`)
	if err != nil {
		t.Fatal(err)
	}

	m, _, _ := compose(s, "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{DisplayName: "a.gcode", Outcome: event.JobFinished}))
	if m.Body != "a.gcode" {
		t.Errorf("body %q", m.Body)
	}
}
