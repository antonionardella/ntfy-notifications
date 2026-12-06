package main

// End to end: the module as a process, with this test playing Prusa Connect.
//
// Unit tests hold each piece. These hold the pieces together as main() wires
// them: the handshake, plugin.info and plugin.configure, the live event
// subscription, the outbox, the sender, and the routes, over the same wire
// protocol the real host speaks and with frames written by the SDK's own event
// types. The module is this test binary run again (see TestMain), so nothing
// has to be built first.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"gopkg.in/yaml.v3"
)

// asChild is set in the environment of the process that is to be the module.
const asChild = "NTFY_E2E_CHILD"

// TestMain makes this test binary the module when it is started as one.
func TestMain(m *testing.M) {
	if os.Getenv(asChild) == "1" {
		main()

		return
	}

	os.Exit(m.Run())
}

const (
	e2ePrinterID     = "5b0c1f3e-0000-4000-8000-00000000c0de"
	e2ePrinterName   = "Core One"
	e2ePrinterSerial = "CZPX1234"
	e2eJobID         = "01a1f702-eabd-74c6-adf6-2609cc6df60b"
)

// feed is the host's event stream: it writes what the test puts in it, or
// refuses, as a host does when the module holds no grant.
type feed struct {
	windows chan busapi.Window
	refuse  error
}

func (f *feed) Subscribe(ctx context.Context, _ busapi.SubscribeParams, write func(busapi.Window) error) error {
	if f.refuse != nil {
		return f.refuse
	}

	for {
		select {
		case window := <-f.windows:
			if err := write(window); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// fleet is the host's printers: one, printing the file the events name. Like the
// host it shows the printer only to a principal that may observe it, and it
// notes whom each call was made for. The module's own work has no principal.
type fleet struct {
	deviceapi.Fleet

	mu    sync.Mutex
	calls []fleetCall
}

// fleetCall is one call the module made to the host's printers.
type fleetCall struct{ Method, Principal string }

// mayObserve says whether a principal may see the printer. Mallory may not.
func mayObserve(principal string) bool { return principal != "person:mallory" }

func (f *fleet) note(method, principal string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, fleetCall{method, principal})
}

func (f *fleet) called(method string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var principals []string

	for _, c := range f.calls {
		if c.Method == method {
			principals = append(principals, c.Principal)
		}
	}

	return principals
}

func (f *fleet) Get(_ context.Context, p deviceapi.GetParams) (deviceapi.Device, error) {
	f.note("get", p.Principal)

	if !mayObserve(p.Principal) {
		return deviceapi.Device{}, errors.New("not found")
	}

	return deviceapi.Device{Kind: "printer", ID: e2ePrinterID, Name: e2ePrinterName, Serial: e2ePrinterSerial, Connected: true}, nil
}

func (f *fleet) List(_ context.Context, p deviceapi.ListParams) (deviceapi.Page, error) {
	f.note("list", p.Principal)

	if !mayObserve(p.Principal) {
		return deviceapi.Page{}, nil
	}

	return deviceapi.Page{Items: []deviceapi.Device{{Kind: "printer", ID: e2ePrinterID, Name: e2ePrinterName, Serial: e2ePrinterSerial, Connected: true}}, Total: 1}, nil
}

func (f *fleet) Jobs(_ context.Context, p deviceapi.JobsParams) (deviceapi.Jobs, error) {
	f.note("jobs", p.Principal)

	if !mayObserve(p.Principal) {
		return deviceapi.Jobs{}, errors.New("not found")
	}

	return deviceapi.Jobs{Current: &deviceapi.Job{DisplayName: "benchy.bgcode", Progress: 100}}, nil
}

// module is a running module and the host side of its connection.
type module struct {
	conn   *wirerpc.Conn
	feed   *feed
	fleet  *fleet
	stderr *lockedBuffer
}

// startModule runs the module and plays the host to it. The config is the
// manifest's defaults with the given keys over them, which is what the host
// sends plugin.configure.
func startModule(t *testing.T, config map[string]any, refuse error) *module {
	t.Helper()

	stderr := &lockedBuffer{}

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), asChild+"=1")
	cmd.Stderr = stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	// The first thing a child writes is one handshake line.
	reader := bufio.NewReader(stdout)

	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("no handshake: %v\n%s", err, stderr.String())
	}

	handshake, err := wire.ParseHandshake(line)
	if err != nil || handshake.Address != wire.StdioAddress {
		t.Fatalf("handshake %q: %v", line, err)
	}

	f := &feed{windows: make(chan busapi.Window, 8), refuse: refuse}

	methods := wirerpc.Methods{}
	maps.Copy(methods, busapi.SubscribeHandler(f))
	printers := &fleet{}
	maps.Copy(methods, deviceapi.Handlers(printers))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	conn, err := wirerpc.NewConn(struct {
		io.Reader
		io.Writer
	}{reader, stdin}, wirerpc.Options{Role: wirerpc.RoleHost, Methods: methods})
	if err != nil {
		t.Fatal(err)
	}

	go func() { _ = conn.Serve(ctx) }()

	if _, err = conn.Call(ctx, wirerpc.MethodInfo, nil); err != nil {
		t.Fatalf("plugin.info: %v\n%s", err, stderr.String())
	}

	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = conn.Call(ctx, wirerpc.MethodConfigure, wirerpc.Settings{Config: raw}); err != nil {
		t.Fatalf("plugin.configure refused the settings the host would send: %v\n%s", err, stderr.String())
	}

	return &module{conn: conn, feed: f, fleet: printers, stderr: stderr}
}

// hostConfig is what the host sends: every option of module.yaml with its
// default, typed as the manifest says, and the given keys over them.
func hostConfig(t *testing.T, over map[string]any) map[string]any {
	t.Helper()

	document, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	declared, err := manifest.Parse("module.yaml", document, yaml.Unmarshal)
	if err != nil {
		t.Fatal(err)
	}

	config := map[string]any{}

	for _, option := range declared.Options {
		switch option.Type {
		case "bool":
			config[option.Key] = option.Default == "true"
		case "int":
			n, convErr := strconv.Atoi(option.Default)
			if convErr != nil {
				t.Fatalf("%s: default %q is not a number", option.Key, option.Default)
			}

			config[option.Key] = n
		default:
			config[option.Key] = option.Default
		}
	}

	maps.Copy(config, over)

	return config
}

// frame is an event as the host publishes it: the SDK's payload in an envelope.
func e2eFrame(t *testing.T, eventType string, payload any) json.RawMessage {
	t.Helper()

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(event.Envelope{
		SpecVersion: "1.0", ID: "01E2E" + strconv.FormatInt(time.Now().UnixNano(), 36), Type: eventType,
		Subject: "device:" + e2ePrinterID, Class: event.ClassState, Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func startedFrame(t *testing.T) json.RawMessage {
	t.Helper()

	return e2eFrame(t, event.TypeDeviceJobStarted, event.JobStarted{
		JobID: e2eJobID, DeviceJobID: "24", Path: "/usb/benchy.bgcode", DisplayName: "benchy.bgcode",
		Started: time.Now().Add(-83 * time.Minute),
	})
}

func settledFrame(t *testing.T, outcome string) json.RawMessage {
	t.Helper()

	return e2eFrame(t, event.TypeDeviceJobSettled, event.JobSettled{
		JobID: e2eJobID, DeviceJobID: "24", Path: "/usb/benchy.bgcode", DisplayName: "benchy.bgcode",
		Started: time.Now().Add(-83 * time.Minute), Ended: time.Now(), Outcome: outcome, Progress: 100,
		TimePrintingS: 4980, TimePrintingKnown: true, FilamentUsedMM: 4200, FilamentUsedKnown: true,
	})
}

// route calls one of the module's routes the way the host does for a person.
func (m *module) route(t *testing.T, method, path, principal, body string) (int, []byte) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	raw, err := m.conn.Call(ctx, routesapi.MethodServe, routesapi.Request{Method: method, Path: path, Principal: principal, Body: []byte(body)})
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}

	var response routesapi.Response
	if err = json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}

	if response.Status == 0 {
		response.Status = http.StatusOK
	}

	return response.Status, response.Body
}

// status asks the module for GET /status the way the host serves a request.
func (m *module) status(t *testing.T) statusReport {
	t.Helper()

	code, body := m.route(t, http.MethodGet, "/status", "person:test", "")
	if code != http.StatusOK {
		t.Fatalf("GET /status answered %d: %s", code, body)
	}

	var report statusReport
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("%v: %s", err, body)
	}

	return report
}

// ntfyOnAnAllowedPort is a fake ntfy server on a port the settings accept, since
// the module refuses the address of any other.
func ntfyOnAnAllowedPort(t *testing.T) (*httptest.Server, *[]seen, *sync.Mutex) {
	t.Helper()

	var (
		mu  sync.Mutex
		got []seen
	)

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		mu.Lock()
		got = append(got, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})
		mu.Unlock()

		_, _ = io.WriteString(w, `{"id":"x","event":"message"}`)
	}))

	for _, port := range ntfyPorts {
		listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}

		_ = server.Listener.Close()
		server.Listener = listener
		server.Start()
		t.Cleanup(server.Close)

		return server, &got, &mu
	}

	t.Skipf("none of the ports %v is free here, and the module accepts no other", ntfyPorts)

	return nil, nil, nil
}

// titles are the titles of the messages the fake server took.
func titles(t *testing.T, got *[]seen, mu *sync.Mutex) []string {
	t.Helper()

	mu.Lock()
	defer mu.Unlock()

	var out []string

	for _, r := range *got {
		var body struct {
			Title string `json:"title"`
		}

		if err := json.Unmarshal(r.Body, &body); err == nil {
			out = append(out, body.Title)
		}
	}

	return out
}

func waitFor(t *testing.T, what string, within time.Duration, ok func() bool, onFail func() string) {
	t.Helper()

	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}

	t.Fatalf("timed out after %v waiting for %s\n%s", within, what, onFail())
}

// A print starts and finishes on a printer the host reports. This is the whole
// job of the extension, in the process it runs as, with the config the host
// sends, and nothing in it is a stand-in but the host and the ntfy server.
func TestEndToEndAPrintThatStartsAndFinishesIsToldAboutOnNtfy(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic", "ntfy_token": goodToken}), nil)

	m.feed.windows <- busapi.Window{Events: []json.RawMessage{startedFrame(t)}, Cursor: "c1"}
	m.feed.windows <- busapi.Window{Events: []json.RawMessage{settledFrame(t, event.JobFinished)}, Cursor: "c2"}

	want := []string{e2ePrinterName + ": print started", e2ePrinterName + ": print finished"}

	waitFor(t, "both notifications", 8*time.Second, func() bool { return len(titles(t, got, mu)) >= 2 }, func() string {
		return fmt.Sprintf("titles so far %v\nmodule log:\n%s", titles(t, got, mu), m.stderr.String())
	})

	mu.Lock()
	defer mu.Unlock()

	for i, r := range *got {
		if r.Method != http.MethodPost || r.Path != "/" || r.Authorization != "Bearer "+goodToken {
			t.Errorf("request %d: %+v", i, r)
		}

		var body struct {
			Topic, Title, Message string
			Priority              int
			Tags                  []string
		}

		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatal(err)
		}

		if body.Topic != "e2e_topic" || body.Title != want[i] || !strings.Contains(body.Message, "benchy.bgcode") || body.Priority == 0 || len(body.Tags) == 0 {
			t.Errorf("message %d: %+v, want the title %q", i, body, want[i])
		}
	}

	if !strings.Contains((*got)[1].Body2(), "Printed for 1h 23m") {
		t.Errorf("the finished text: %s", (*got)[1].Body)
	}
}

// Body2 is the message text of a seen request.
func (s seen) Body2() string {
	var body struct{ Message string }

	_ = json.Unmarshal(s.Body, &body)

	return body.Message
}

// The status the page shows is the truth about the process behind it: events
// arrived, a message went, and the subscription is open.
func TestEndToEndTheStatusReportsWhatHappened(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic"}), nil)

	if before := m.status(t); !before.Configured {
		t.Errorf("not configured after plugin.configure: %+v", before)
	}

	m.feed.windows <- busapi.Window{Events: []json.RawMessage{startedFrame(t), settledFrame(t, event.JobFailed)}, Cursor: "c1"}

	waitFor(t, "the notifications", 8*time.Second, func() bool { return len(titles(t, got, mu)) >= 2 }, func() string {
		return fmt.Sprintf("titles %v\n%s", titles(t, got, mu), m.stderr.String())
	})

	if first := m.status(t); first.Version != fmt.Sprint(release) || first.StartedAt == "" {
		t.Errorf("the status does not say which build is running: %+v", first)
	}

	var report statusReport

	waitFor(t, "the status to show the outcome", 5*time.Second, func() bool {
		report = m.status(t)

		return report.LastMessage != nil
	}, func() string { return fmt.Sprintf("%+v", report) })

	if !report.Listening || report.Events != 2 || report.LastEventAt == "" || report.LastError != "" || !report.LastMessage.OK {
		t.Errorf("%+v / %+v", report, report.LastMessage)
	}

	if !strings.Contains(report.LastMessage.Title, "print") {
		t.Errorf("the last message: %+v", report.LastMessage)
	}

	// And what it decided about the last event, which is how a print that was
	// passed over differs from one that never arrived.
	if d := report.LastEvent; d == nil || d.Decision != decidedQueued || d.Printer != e2ePrinterName || d.Kind != "failed" {
		t.Errorf("the last event's decision: %+v", d)
	}
}

// The failure that sends nothing and says nothing: the host refuses the
// subscription. The module has to say so, on the route the page reads.
func TestEndToEndARefusedSubscriptionIsOnTheStatus(t *testing.T) {
	server, _, _ := ntfyOnAnAllowedPort(t)

	refusal := fmt.Errorf("%w: sink:ntfy-notifications takes observe, and the instance declares no such permission for its own work", busapi.ErrDenied)
	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic"}), refusal)

	var report statusReport

	waitFor(t, "the status to name the refusal", 8*time.Second, func() bool {
		report = m.status(t)

		return report.LastError != ""
	}, func() string { return fmt.Sprintf("%+v\nmodule log:\n%s", report, m.stderr.String()) })

	if report.Listening || report.Events != 0 {
		t.Errorf("%+v", report)
	}

	if !strings.Contains(report.LastError, "may not subscribe") && !strings.Contains(report.LastError, "denied") {
		t.Errorf("last_error %q does not say the subscription was refused", report.LastError)
	}
}

// Events that arrive before an extension has a topic are not told about, and
// the page says it is not set up.
func TestEndToEndNothingIsSentWithoutATopic(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": ""}), nil)

	m.feed.windows <- busapi.Window{Events: []json.RawMessage{startedFrame(t)}, Cursor: "c1"}

	waitFor(t, "the event to arrive", 5*time.Second, func() bool { return m.status(t).Events == 1 }, func() string { return m.stderr.String() })

	time.Sleep(200 * time.Millisecond)

	if got := titles(t, got, mu); len(got) != 0 {
		t.Errorf("messages were sent without a topic: %v", got)
	}

	if report := m.status(t); report.Configured {
		t.Errorf("%+v", report)
	}
}

// What the host sends for a module that has never been configured by a person
// is every default, and the module must accept that and start.
func TestEndToEndEveryDefaultOfTheManifestIsAcceptedByTheModule(t *testing.T) {
	config := hostConfig(t, nil)

	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}

	var s Settings
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("the defaults of module.yaml, typed as the host sends them, are not read: %v", err)
	}

	if err = s.validate(); err != nil {
		t.Fatalf("the defaults of module.yaml are not valid settings: %v", err)
	}

	for _, kind := range kinds {
		if _, ok := s.Rules[kind]; !ok {
			t.Errorf("no rule for %s", kind)
		}
	}

	if errors.Is(err, io.EOF) || bytes.Contains(raw, []byte("null")) {
		t.Errorf("odd defaults: %s", raw)
	}
}

// A test is run by a person, so what it shows of the printers is what that person
// may observe: asked for as them, a printer they cannot see is not in the message
// that goes to ntfy nor in the answer the page gets. The events the module
// follows are its own, and are asked for as the module.
func TestEndToEndATestAsksForPrintersAsTheCallerAndShowsNoPrinterTheyCannotObserve(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic"}), nil)

	test := func(principal string) (printer string) {
		code, body := m.route(t, http.MethodPost, "/test", principal, `{"kind":"finished"}`)
		if code != http.StatusOK {
			t.Fatalf("POST /test for %s answered %d: %s", principal, code, body)
		}

		var answer struct{ Printer string }
		if err := json.Unmarshal(body, &answer); err != nil {
			t.Fatal(err)
		}

		return answer.Printer
	}

	if printer := test("person:alice"); printer != e2ePrinterName {
		t.Errorf("alice, who may observe the printer, was shown %q", printer)
	}

	if printer := test("person:mallory"); printer != samplePrinter {
		t.Errorf("mallory, who may not, was shown %q", printer)
	}

	waitFor(t, "both test messages", 5*time.Second, func() bool { return len(titles(t, got, mu)) >= 2 }, func() string { return m.stderr.String() })

	seenTitles := titles(t, got, mu)
	if !strings.Contains(seenTitles[0], e2ePrinterName) {
		t.Errorf("alice's message: %q", seenTitles[0])
	}

	if strings.Contains(seenTitles[1], e2ePrinterName) || !strings.Contains(seenTitles[1], samplePrinter) {
		t.Errorf("mallory's message names a printer she may not observe, or no sample one: %q", seenTitles[1])
	}

	// Every lookup a route made was for the person who asked, never for the module.
	for _, method := range []string{"list", "jobs"} {
		principals := m.fleet.called(method)
		if len(principals) == 0 {
			t.Errorf("the test never asked the host for %s", method)
		}

		for _, p := range principals {
			if p != "person:alice" && p != "person:mallory" {
				t.Errorf("%s was asked for as %q, which is not the caller", method, p)
			}
		}
	}

	if got := m.fleet.called("get"); len(got) != 0 {
		t.Errorf("a test made %d device.get calls, none of which it needs", len(got))
	}
}

// The module's own lookups, for the events it follows, carry no principal.
func TestEndToEndTheEventsOfAPrintAreLookedUpAsTheModuleItself(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic"}), nil)

	m.feed.windows <- busapi.Window{Events: []json.RawMessage{startedFrame(t)}, Cursor: "c1"}

	waitFor(t, "the notification", 8*time.Second, func() bool { return len(titles(t, got, mu)) >= 1 }, func() string { return m.stderr.String() })

	principals := m.fleet.called("get")
	if len(principals) == 0 {
		t.Fatal("the printer was never looked up")
	}

	for _, p := range principals {
		if p != "" {
			t.Errorf("an event's printer was looked up as %q, not as the module", p)
		}
	}
}

// connectOnAnAllowedPort is a fake Prusa Connect server on a port the module
// accepts for its address, that answers a camera's snapshot and notes who asked
// for which.
func connectOnAnAllowedPort(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()

	var (
		mu    sync.Mutex
		asked []string
	)

	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()

		if r.Header.Get("Authorization") != "Bearer connect-token" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("\xff\xd8\xffJPEGDATA"))
	}))

	for _, port := range connectPorts {
		listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}

		_ = server.Listener.Close()
		server.Listener = listener
		server.Start()
		t.Cleanup(server.Close)

		return server, func() []string {
			mu.Lock()
			defer mu.Unlock()

			return append([]string(nil), asked...)
		}
	}

	t.Skipf("none of the ports %v is free here, and the module accepts no other for the Connect address", connectPorts)

	return nil, nil
}

// The cameras setting names a camera for every printer anyone chose one for. A
// camera test asked for by a person who may not observe that printer must not
// photograph it, and must not say what it is called. This is the same test run
// for two people, over the wire, against a Connect that notes what is asked of it.
func TestEndToEndACameraTestPhotographsOnlyWhatTheCallerMayObserve(t *testing.T) {
	ntfy, _, _ := ntfyOnAnAllowedPort(t)
	connect, asked := connectOnAnAllowedPort(t)

	config := map[string]any{
		"ntfy_url": ntfy.URL, "ntfy_topic": "e2e_topic",
		"connect_url": connect.URL, "connect_token": "connect-token",
		"cameras":        `{"` + e2ePrinterSerial + `":"bench-cam","HIDDEN-SERIAL":"secret-cam"}`,
		"image_finished": "camera",
	}

	m := startModule(t, hostConfig(t, config), nil)

	run := func(principal string) (printer, problem string) {
		code, body := m.route(t, http.MethodPost, "/test", principal, `{"kind":"finished"}`)
		if code != http.StatusOK {
			t.Fatalf("POST /test for %s answered %d: %s", principal, code, body)
		}

		var answer struct {
			Printer string `json:"printer"`
			Problem string `json:"picture_problem"`
		}

		if err := json.Unmarshal(body, &answer); err != nil {
			t.Fatal(err)
		}

		return answer.Printer, answer.Problem
	}

	printer, problem := run("person:alice")
	if printer != e2ePrinterName || problem != "" {
		t.Errorf("alice: printer %q, problem %q", printer, problem)
	}

	if got := asked(); len(got) != 1 || got[0] != "/api/v1/cameras/bench-cam/snapshot" {
		t.Fatalf("after alice, Connect was asked for %v: want her printer's camera and nothing else", got)
	}

	before := len(asked())
	printer, problem = run("person:mallory")

	if got := asked(); len(got) != before {
		t.Errorf("Connect was asked for a picture on behalf of a person who may observe no printer: %v", got[before:])
	}

	for _, leaked := range []string{e2ePrinterName, e2ePrinterSerial, "bench-cam", "HIDDEN-SERIAL", "secret-cam"} {
		if strings.Contains(printer, leaked) || strings.Contains(problem, leaked) {
			t.Errorf("mallory was told %q: printer %q, problem %q", leaked, printer, problem)
		}
	}

	if printer != samplePrinter {
		t.Errorf("mallory was shown the printer %q, not the sample", printer)
	}
}

// The status says which printer did what, and so it is for the printers the
// person asking may observe. Here the module follows a real print, and two
// people ask what happened: the host shows the printer to one and not the other.
func TestEndToEndTheStatusNamesAPrinterOnlyToAPersonWhoMayObserveIt(t *testing.T) {
	server, got, mu := ntfyOnAnAllowedPort(t)

	m := startModule(t, hostConfig(t, map[string]any{"ntfy_url": server.URL, "ntfy_topic": "e2e_topic"}), nil)

	m.feed.windows <- busapi.Window{Events: []json.RawMessage{startedFrame(t), settledFrame(t, event.JobFinished)}, Cursor: "c1"}

	waitFor(t, "both notifications", 8*time.Second, func() bool { return len(titles(t, got, mu)) >= 2 }, func() string { return m.stderr.String() })

	var alice statusReport

	waitFor(t, "the status to show the outcome to a person who may see the printer", 5*time.Second, func() bool {
		code, body := m.route(t, http.MethodGet, "/status", "person:alice", "")
		if code != http.StatusOK || json.Unmarshal(body, &alice) != nil {
			return false
		}

		return alice.LastMessage != nil
	}, func() string { return fmt.Sprintf("%+v", alice) })

	if alice.LastEvent == nil || alice.LastEvent.Printer != e2ePrinterName || !strings.Contains(alice.LastMessage.Title, e2ePrinterName) {
		t.Errorf("alice, who may observe the printer: %+v / %+v", alice.LastEvent, alice.LastMessage)
	}

	code, body := m.route(t, http.MethodGet, "/status", "person:mallory", "")
	if code != http.StatusOK {
		t.Fatalf("GET /status for mallory answered %d: %s", code, body)
	}

	for _, leaked := range []string{e2ePrinterName, "print finished", "benchy", e2ePrinterID} {
		if strings.Contains(string(body), leaked) {
			t.Errorf("mallory, who may not observe the printer, was told %q: %s", leaked, body)
		}
	}

	var mallory statusReport
	if err := json.Unmarshal(body, &mallory); err != nil {
		t.Fatal(err)
	}

	// She still learns whether the extension works, which names no printer.
	if mallory.LastEvent != nil || mallory.LastMessage != nil || !mallory.Listening || mallory.Events != 2 {
		t.Errorf("mallory: %+v", mallory)
	}

	// The host was asked about the printer as each of them.
	principals := m.fleet.called("get")
	for _, want := range []string{"person:alice", "person:mallory"} {
		if !slices.Contains(principals, want) {
			t.Errorf("the host was never asked whether %s may observe the printer: %v", want, principals)
		}
	}
}
