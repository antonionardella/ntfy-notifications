package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"gopkg.in/yaml.v3"
)

// fakeClock is a clock a test moves.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.t = c.t.Add(d)
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)} }

func tracked(c *fakeClock) *activity { return &activity{now: c.now} }

func TestNothingIsListeningUntilASubscriptionIsMade(t *testing.T) {
	c := newFakeClock()
	a := tracked(c)

	if r := a.report(true); r.Listening || r.LastError != "" || r.Events != 0 || r.LastMessage != nil || !r.Configured {
		t.Errorf("%+v", r)
	}
}

// A subscription the host refuses fails at once. One it takes may then be quiet
// for hours, so staying open is what counts as listening.
func TestASubscriptionThatStaysOpenIsListeningAndOneThatIsRefusedIsNot(t *testing.T) {
	c := newFakeClock()
	a := tracked(c)

	a.attempt()

	if a.report(true).Listening {
		t.Error("listening the instant the subscription was made")
	}

	c.advance(listenAfter + time.Second)

	if !a.report(true).Listening {
		t.Error("not listening after a subscription stayed open without an error")
	}

	a.ended(errors.New("busapi: the instance may not subscribe as that: sink:ntfy-notifications takes observe"))

	r := a.report(true)
	if r.Listening || !strings.Contains(r.LastError, "takes observe") || r.LastErrorAt == "" {
		t.Errorf("after a refusal: %+v", r)
	}

	// The next attempt does not forget why the last one failed.
	a.attempt()

	if r = a.report(true); r.Listening || r.LastError == "" {
		t.Errorf("a new attempt: %+v", r)
	}
}

func TestAWindowMeansListeningAtOnceAndCountsItsEvents(t *testing.T) {
	c := newFakeClock()
	a := tracked(c)

	a.attempt()
	a.window(0) // an idle window: nothing happened, but the host is talking.

	r := a.report(true)
	if !r.Listening || r.Events != 0 || r.LastEventAt != "" {
		t.Errorf("an idle window: %+v", r)
	}

	c.advance(time.Minute)
	a.window(3)
	a.window(2)

	r = a.report(true)
	if r.Events != 5 || r.LastEventAt != "2026-11-29T12:01:00Z" {
		t.Errorf("%+v", r)
	}
}

func TestACleanEndOfASubscriptionIsNoError(t *testing.T) {
	a := tracked(newFakeClock())

	a.attempt()
	a.ended(nil)

	if r := a.report(true); r.LastError != "" || r.Listening {
		t.Errorf("%+v", r)
	}
}

func TestTheNilActivityDoesNothingAndSaysOnlyWhetherItIsSetUp(t *testing.T) {
	var a *activity

	a.attempt()
	a.window(1)
	a.ended(errors.New("x"))
	a.delivered(Message{Title: "t"}, nil)

	if r := a.report(true); !r.Configured || r.Listening || r.Events != 0 {
		t.Errorf("%+v", r)
	}

	if a.report(false).Configured {
		t.Error("configured")
	}
}

func TestWhatBecameOfTheLastMessageIsKeptAndNeverHoldsTheToken(t *testing.T) {
	c := newFakeClock()
	a := tracked(c)

	a.delivered(Message{Title: "Core One: print finished"}, nil, goodToken)

	r := a.report(true)
	if r.LastMessage == nil || !r.LastMessage.OK || r.LastMessage.Reason != "" || r.LastMessage.Title != "Core One: print finished" || r.LastMessage.At != "2026-11-29T12:00:00Z" {
		t.Fatalf("%+v", r.LastMessage)
	}

	c.advance(time.Hour)
	a.delivered(Message{Title: "Core One: print failed"}, &sendError{Status: 401, Reason: "ntfy does not accept the access token (HTTP 401)"}, goodToken)

	r = a.report(true)
	if r.LastMessage.OK || !strings.Contains(r.LastMessage.Reason, "does not accept the access token") || r.LastMessage.Title != "Core One: print failed" {
		t.Errorf("%+v", r.LastMessage)
	}

	a.delivered(Message{Title: "t"}, errors.New("the dial failed for "+goodToken+" twice"), goodToken)

	if got := a.report(true).LastMessage.Reason; !strings.Contains(got, "the dial failed") || strings.Contains(got, goodToken) {
		t.Errorf("reason %q", got)
	}

	a.delivered(Message{Title: "t"}, errors.New(strings.Repeat("x", 2000)), goodToken)

	if got := a.report(true).LastMessage.Reason; len([]rune(got)) > maxReason+5 {
		t.Errorf("%d characters of reason", len([]rune(got)))
	}
}

// A report is a copy: what a caller does to it must not reach the tracker.
func TestAReportIsACopy(t *testing.T) {
	a := tracked(newFakeClock())
	a.delivered(Message{Title: "t"}, nil)

	r := a.report(true)
	r.LastMessage.Title = "changed"

	if a.report(true).LastMessage.Title != "t" {
		t.Error("the tracker was changed through a report")
	}
}

// The page reads these names, so they are a contract with ui/src/status.ts.
func TestTheReportIsWrittenWithTheNamesThePageReads(t *testing.T) {
	a := tracked(newFakeClock())
	a.delivered(Message{Title: "t"}, nil)

	encoded, err := json.Marshal(a.report(true))
	if err != nil {
		t.Fatal(err)
	}

	var keys map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &keys); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"configured", "listening", "last_error", "last_error_at", "events", "last_event_at", "last_message"} {
		if _, ok := keys[key]; !ok {
			t.Errorf("no %q in %s", key, encoded)
		}
	}

	var message map[string]json.RawMessage
	if err = json.Unmarshal(keys["last_message"], &message); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"title", "at", "ok", "reason"} {
		if _, ok := message[key]; !ok {
			t.Errorf("no %q in last_message: %s", key, keys["last_message"])
		}
	}

	if none, _ := json.Marshal(tracked(newFakeClock()).report(true)); !strings.Contains(string(none), `"last_message":null`) {
		t.Errorf("no message yet should be null: %s", none)
	}
}

func TestStatusUnderConcurrentUseIsSafe(t *testing.T) {
	a := newActivity()

	var wg sync.WaitGroup

	for range 8 {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for range 200 {
				a.attempt()
				a.window(1)
				a.delivered(Message{Title: "t"}, nil)
				a.ended(errors.New("x"))
				_ = a.report(true)
			}
		}()
	}

	wg.Wait()
}

// The real failure: the host refuses the subscription, because the extension was
// installed without the permission to read events, and says so each time. The
// page has to be able to show it.
func TestAFollowerThatTheHostRefusesReportsWhy(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	refusal := errors.New("bus.subscribe: busapi: the instance may not subscribe as that: sink:ntfy-notifications takes observe, and the instance declares no such permission for its own work")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	r.f.subscribe = func(context.Context, busapi.SubscribeParams, func(busapi.Window) error) error {
		cancel()

		return refusal
	}

	done := make(chan struct{})

	go func() { r.f.Run(ctx); close(done) }()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the follower did not stop")
	}

	got := r.f.act.report(true)
	if got.Listening || !strings.Contains(got.LastError, "takes observe") || got.Events != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAFollowerThatIsGivenEventsReportsThem(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	delivered := make(chan struct{})

	r.f.subscribe = func(ctx context.Context, _ busapi.SubscribeParams, on func(busapi.Window) error) error {
		_ = on(busapi.Window{Events: []json.RawMessage{start(t, "j1", "abc"), settle(t, "j1", "abc", "finished")}, Cursor: "c1"})

		close(delivered)
		<-ctx.Done()

		return ctx.Err()
	}

	done := make(chan struct{})

	go func() { r.f.Run(ctx); close(done) }()

	<-delivered

	got := r.f.act.report(true)
	if !got.Listening || got.Events != 2 || got.LastEventAt == "" || got.LastError != "" {
		t.Errorf("%+v", got)
	}

	cancel()
	<-done
}

func TestTheOutboxTellsWhatBecameOfEachMessageOnceItIsDone(t *testing.T) {
	type result struct {
		title string
		err   error
	}

	var (
		mu   sync.Mutex
		done []result
	)

	record := func(o *outbox) {
		o.done = func(m Message, err error) {
			mu.Lock()
			defer mu.Unlock()

			done = append(done, result{m.Title, err})
		}
	}

	results := func() []result {
		mu.Lock()
		defer mu.Unlock()

		return append([]result(nil), done...)
	}

	// Sent after a retry: one report, and it is the success.
	d := &deliveries{fails: []error{&sendError{Temporary: true, Reason: "down"}}}
	o, _ := runOutboxWith(t, d, record, time.Millisecond, time.Millisecond)
	o.Put(ready(Message{Title: "retried"}))
	eventually(t, "the retried message", func() bool { return len(results()) == 1 })

	if got := results()[0]; got.title != "retried" || got.err != nil {
		t.Errorf("%+v", got)
	}

	// Refused for good: one report, with the reason.
	d.mu.Lock()
	d.fails = []error{&sendError{Status: 401, Reason: "no"}}
	d.mu.Unlock()
	o.Put(ready(Message{Title: "refused"}))
	eventually(t, "the refused message", func() bool { return len(results()) == 2 })

	if got := results()[1]; got.title != "refused" || got.err == nil {
		t.Errorf("%+v", got)
	}

	// Given up on after every wait: one report, the last error.
	d.mu.Lock()
	d.fails = []error{&sendError{Temporary: true, Reason: "a"}, &sendError{Temporary: true, Reason: "b"}, &sendError{Temporary: true, Reason: "c"}}
	d.mu.Unlock()
	o.Put(ready(Message{Title: "given up"}))
	eventually(t, "the message that was given up on", func() bool { return len(results()) == 3 })

	if got := results()[2]; got.title != "given up" || got.err == nil {
		t.Errorf("%+v", got)
	}
}

func TestTheStatusRouteSaysWhetherTheModuleIsSetUpWhenItHasNothingElseToSay(t *testing.T) {
	use(t, Settings{})

	rec := call(t, nil, http.MethodGet, "/status")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	var got statusReport
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Configured || got.Listening {
		t.Errorf("%+v", got)
	}

	use(t, defaults(t)) // has a topic

	if err := json.Unmarshal(call(t, nil, http.MethodGet, "/status").Body.Bytes(), &got); err != nil || !got.Configured {
		t.Errorf("%+v %v", got, err)
	}
}

func TestTheStatusRouteAnswersWhatTheModuleReports(t *testing.T) {
	use(t, defaults(t))

	a := tracked(newFakeClock())
	a.attempt()
	a.ended(errors.New("takes observe"))
	a.delivered(Message{Title: "t"}, nil)

	rec := httptestRecorder(t, testKit{status: func() statusReport { return a.report(true) }}, http.MethodGet, "/status")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "takes observe") || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestTheStatusRouteIsNotAWayToSendOrChangeAnything(t *testing.T) {
	use(t, defaults(t))

	sent := false
	send := func(context.Context, Message) error { sent = true; return nil }

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if rec := call(t, send, method, "/status"); rec.Code == http.StatusOK {
			t.Errorf("%s /status was answered", method)
		}
	}

	_ = call(t, send, http.MethodGet, "/status")

	if sent {
		t.Error("reading the status sent a message")
	}
}

// What the module decides about a print event is on the page and in the log,
// because every reason a print passes without a message looks, from outside,
// like a message that was lost.
func decisionOf(t *testing.T, r *rig) decision {
	t.Helper()

	got := r.f.act.report(true).LastEvent
	if got == nil {
		t.Fatalf("no decision was recorded\nlog: %s", r.logs.String())
	}

	return *got
}

func TestAPrintThatIsToldAboutIsRecordedAsQueuedWithItsPrinter(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	r.feed(start(t, "j1", "abc"))

	d := decisionOf(t, r)
	if d.Decision != decidedQueued || d.Kind != "started" || d.Printer != "Core One" || d.At == "" {
		t.Errorf("%+v", d)
	}

	if !strings.Contains(r.logs.String(), "decision=queued") {
		t.Errorf("the log does not say it: %s", r.logs.String())
	}
}

func TestAnEventWithNoTopicIsRecordedAsIgnoredForThatReason(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	use(t, Settings{})
	r.feed(start(t, "j1", "abc"))

	if d := decisionOf(t, r); d.Decision != decidedNoTopic {
		t.Errorf("%+v", d)
	}

	if len(r.q.titles()) != 0 {
		t.Errorf("a message was queued with no topic: %v", r.q.titles())
	}
}

func TestAMutedPrintersEventIsRecordedAsMuted(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	useRaw(t, `,"muted_printers":"SER-RIG"`)
	r.feed(start(t, "j1", "rig"))

	if d := decisionOf(t, r); d.Decision != decidedMuted || d.Printer != "Test rig" {
		t.Errorf("%+v", d)
	}
}

// A message that is switched off is decided when its work runs, after it was
// queued, so the last word on it is that it was switched off.
func TestAMessageThatIsSwitchedOffIsRecordedAsSuch(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	useRaw(t, `,"notify_started":"false"`)
	r.feed(start(t, "j1", "abc"))

	d := decisionOf(t, r)
	if d.Decision != decidedSwitchOff || d.Kind != "started" || d.Printer != "Core One" {
		t.Errorf("%+v", d)
	}

	if len(r.q.titles()) != 0 {
		t.Errorf("a switched-off message was sent: %v", r.q.titles())
	}
}

func TestAnEventThatWasAlreadyToldAboutIsRecordedAsADuplicate(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	r.feed(start(t, "j1", "abc"), start(t, "j1", "abc"))

	if d := decisionOf(t, r); d.Decision != decidedDuplicate {
		t.Errorf("%+v", d)
	}

	if len(r.q.titles()) != 1 {
		t.Errorf("queued %v, want one", r.q.titles())
	}
}

func TestAQueueThatIsFullIsRecordedAsSuch(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()
	r.f.put = func(work) bool { return false }

	r.feed(start(t, "j1", "abc"))

	if d := decisionOf(t, r); d.Decision != decidedQueueFull {
		t.Errorf("%+v", d)
	}
}

func TestADialogAndAnOfflinePrinterAreRecordedToo(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	r.feed(dialogFrame(t, "abc", "7", "Filament runout"))

	if d := decisionOf(t, r); d.Decision != decidedQueued || d.Kind != "attention" {
		t.Errorf("a dialog: %+v", d)
	}

	r.feed(start(t, "j9", "abc"), presenceFrame(t, "abc", false))

	if d := decisionOf(t, r); d.Decision != decidedQueued || d.Kind != "lost" {
		t.Errorf("an offline printer: %+v", d)
	}
}

func TestEventsThatAreNotFollowedLeaveNoDecision(t *testing.T) {
	r := newFollower(t)
	r.f.act = newActivity()

	r.feed(frame(t, "device.telemetry.sample", "abc", json.RawMessage(`{}`)))

	if got := r.f.act.report(true).LastEvent; got != nil {
		t.Errorf("%+v", got)
	}
}

// The binary says which release it is, and the manifest says which it is
// declared as. A module whose two disagree is installed as one and reports as
// the other.
func TestTheReleaseTheBinaryReportsIsTheManifestsVersion(t *testing.T) {
	document, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	declared, err := manifest.Parse("module.yaml", document, yaml.Unmarshal)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := fmt.Sprint(release), fmt.Sprint(declared.Version); got != want {
		t.Errorf("main.go reports %s and module.yaml declares %s", got, want)
	}
}

// What the status says names a printer and what it did, so it is shown to a person
// only for the printers they may observe.
func reportAbout(device string) statusReport {
	return statusReport{
		Configured: true, Listening: true, Events: 4, LastEventAt: "2026-11-29T12:00:00Z",
		LastEvent:   &decision{Device: device, Event: "device.job.settled", Kind: "finished", Printer: "Core One", Decision: decidedQueued, At: "2026-11-29T12:00:00Z"},
		LastMessage: &outcome{Device: device, Title: "Core One: print finished", At: "2026-11-29T12:00:01Z", OK: true},
	}
}

func TestAStatusAboutAPrinterTheCallerMayObserveIsShownWhole(t *testing.T) {
	got := reportAbout("p1").forCaller(func(string) bool { return true })

	if got.LastEvent == nil || got.LastMessage == nil || got.LastEvent.Printer != "Core One" || got.LastMessage.Title == "" {
		t.Errorf("%+v", got)
	}
}

func TestAStatusAboutAPrinterTheCallerMayNotObserveLeavesItOutAltogether(t *testing.T) {
	got := reportAbout("p1").forCaller(func(string) bool { return false })

	if got.LastEvent != nil || got.LastMessage != nil {
		t.Errorf("the entries about a printer the caller may not observe are still there: %+v / %+v", got.LastEvent, got.LastMessage)
	}

	// What does not name a printer stays, so a person who may see none still learns
	// whether the extension is working.
	if !got.Configured || !got.Listening || got.Events != 4 || got.LastEventAt == "" {
		t.Errorf("the rest of the report was cut as well: %+v", got)
	}
}

func TestAnEntryThatIsAboutNoPrinterIsNeverCheckedAndAlwaysShown(t *testing.T) {
	asked := 0
	got := reportAbout("").forCaller(func(string) bool { asked++; return false })

	if got.LastEvent == nil || got.LastMessage == nil || asked != 0 {
		t.Errorf("asked %d times, entries %+v / %+v", asked, got.LastEvent, got.LastMessage)
	}
}

func TestAPrinterIsCheckedOnceHoweverManyEntriesAreAboutIt(t *testing.T) {
	asked := map[string]int{}
	_ = reportAbout("p1").forCaller(func(d string) bool { asked[d]++; return true })

	if asked["p1"] != 1 {
		t.Errorf("asked %v", asked)
	}
}

func TestTheEntriesOfTwoPrintersAreCheckedApart(t *testing.T) {
	r := reportAbout("p1")
	r.LastMessage.Device = "p2"

	got := r.forCaller(func(d string) bool { return d == "p1" })

	if got.LastEvent == nil || got.LastMessage != nil {
		t.Errorf("%+v / %+v", got.LastEvent, got.LastMessage)
	}
}

func TestAReportIsNeverWrittenWithThePrintersId(t *testing.T) {
	encoded, err := json.Marshal(reportAbout("5b0c1f3e-0000-4000-8000-00000000c0de"))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(encoded), "5b0c1f3e") || strings.Contains(string(encoded), "device\"") {
		t.Errorf("the id of a printer is in what the page is sent: %s", encoded)
	}
}

func TestCuttingAReportDownLeavesTheOriginalAlone(t *testing.T) {
	r := reportAbout("p1")
	_ = r.forCaller(func(string) bool { return false })

	if r.LastEvent == nil || r.LastMessage == nil {
		t.Error("the tracker's own report was changed")
	}
}

// The route asks as the caller, and a kit that cannot say who may observe what
// shows nobody a printer.
func TestTheStatusRouteShowsAPrinterOnlyToAPersonWhoMayObserveIt(t *testing.T) {
	use(t, defaults(t))

	kit := testKit{
		status: func() statusReport { return reportAbout("p1") },
		observable: func(_ context.Context, principal, device string) bool {
			return principal == "person:alice" && device == "p1"
		},
	}

	call := func(principal string) statusReport {
		req, err := routesapi.Request{Method: http.MethodGet, Path: "/status", Principal: principal}.HTTP(context.Background())
		if err != nil {
			t.Fatal(err)
		}

		rec := httptest.NewRecorder()
		routes(func(context.Context, Message) error { return nil }, kit).ServeHTTP(rec, req)

		var got statusReport
		if err = json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}

		if principal != "person:alice" && (strings.Contains(rec.Body.String(), "Core One") || strings.Contains(rec.Body.String(), "print finished")) {
			t.Errorf("%s was told about a printer they may not observe: %s", principal, rec.Body)
		}

		return got
	}

	if got := call("person:alice"); got.LastEvent == nil || got.LastMessage == nil {
		t.Errorf("alice: %+v", got)
	}

	if got := call("person:mallory"); got.LastEvent != nil || got.LastMessage != nil || !got.Listening {
		t.Errorf("mallory: %+v", got)
	}

	if got := call(""); got.LastEvent != nil {
		t.Errorf("a request that did not come through the host was shown a printer: %+v", got)
	}

	// With no way to check, no one is shown a printer.
	rec := httptest.NewRecorder()
	routes(func(context.Context, Message) error { return nil }, testKit{status: kit.status}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/status", nil))

	if strings.Contains(rec.Body.String(), "Core One") {
		t.Errorf("shown with no way to check: %s", rec.Body)
	}
}

func TestTheReportSaysWhichBuildIsRunningAndSinceWhen(t *testing.T) {
	c := newFakeClock()
	a := &activity{now: c.now, started: c.t, version: "0.1.1"}

	c.advance(time.Hour)

	got := a.report(true)
	if got.Version != "0.1.1" || got.StartedAt != "2026-11-29T12:00:00Z" {
		t.Errorf("%+v", got)
	}

	// A new process says it is new.
	if again := newActivity().report(true); again.StartedAt == "" {
		t.Error("a new activity reports no start")
	}
}
