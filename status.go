package main

import (
	"strings"
	"sync"
	"time"
)

// listenAfter is how long a subscription has to stay open, with no error, before
// the module says it is listening. A subscription the host refuses fails at
// once, and one that is taken may then be quiet for hours, because nothing
// prints.
const listenAfter = 3 * time.Second

// maxReason is how much of an error the page is given.
const maxReason = 300

// activity is what the module can say about itself: whether print events reach
// it, and what became of the last notification. It exists because a module
// that is installed without the permission to read events, or whose messages
// ntfy refuses, would otherwise fail where only the server's log shows it.
// Every method is safe on the nil value, which does nothing, and from any
// goroutine.
type activity struct {
	mu  sync.Mutex
	now func() time.Time

	// version and started say which build this is and since when it has run, so
	// that a page can tell a reinstall that took effect from one a running server
	// has not read yet, and a module that keeps restarting from one that does not.
	version string
	started time.Time

	// attempting is when the open subscription began, zero while none is open.
	attempting time.Time
	// received is whether the open subscription has delivered a window.
	received bool

	events      int
	lastEventAt time.Time

	lastErr   string
	lastErrAt time.Time

	last *outcome

	lastEvent *decision
}

// What the module decided about an event. Each is a reason a print can pass
// without a message, and none of them is an error, so none would otherwise leave
// a trace anywhere.
const (
	decidedQueued    = "queued"       // a message was made and is being sent.
	decidedNoTopic   = "no_topic"     // there is nowhere to send to.
	decidedMuted     = "muted"        // the printer is on the muted list.
	decidedSwitchOff = "switched_off" // that type of message is switched off.
	decidedEmpty     = "empty"        // the templates came out empty.
	decidedDuplicate = "duplicate"    // the same event was already told about.
	decidedQueueFull = "queue_full"   // too many messages were waiting.
	decidedUnreadble = "unreadable"   // the event could not be understood.
)

// decision is what became of one event the module follows.
type decision struct {
	// Device is the printer the event was about, as the host names it, and is
	// never written out (see outcome).
	Device string `json:"-"`
	// Event is the type of event as the host names it.
	Event string `json:"event"`
	// Kind is the type of message it called for, such as finished, when that was
	// worked out.
	Kind string `json:"kind"`
	// Printer is the printer's name, or empty when it was not known.
	Printer  string `json:"printer"`
	Decision string `json:"decision"`
	// At is when it was decided, RFC 3339 in UTC.
	At string `json:"at"`
}

// outcome is what became of one notification.
type outcome struct {
	// Device is the printer the message was about. It is never written out: it is
	// how a report is cut down to what the person asking may see.
	Device string `json:"-"`
	Title  string `json:"title"`
	At     string `json:"at"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// statusReport is what GET /status answers. Times are RFC 3339 in UTC, or empty
// when the thing has not happened since the module started.
type statusReport struct {
	// Version is the release of the running module, and StartedAt when this
	// process began, RFC 3339 in UTC.
	Version     string   `json:"version"`
	StartedAt   string   `json:"started_at"`
	Configured  bool     `json:"configured"`
	Listening   bool     `json:"listening"`
	LastError   string   `json:"last_error"`
	LastErrorAt string   `json:"last_error_at"`
	Events      int      `json:"events"`
	LastEventAt string   `json:"last_event_at"`
	LastMessage *outcome `json:"last_message"`
	// LastEvent is what the module decided about the last print event, or null
	// when none has come that it follows.
	LastEvent *decision `json:"last_event"`
}

func newActivity() *activity { return &activity{now: time.Now, started: time.Now()} }

func (a *activity) clock() time.Time {
	if a.now != nil {
		return a.now()
	}

	return time.Now()
}

// attempt notes that a subscription to the host's events is being made.
func (a *activity) attempt() {
	if a == nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.attempting, a.received = a.clock(), false
}

// window notes that the subscription delivered a window of events.
func (a *activity) window(events int) {
	if a == nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.received = true

	if events > 0 {
		a.events += events
		a.lastEventAt = a.clock()
	}
}

// ended notes that the subscription is over, and why. The error is what the host
// said, such as that this extension may not read events.
func (a *activity) ended(err error) {
	if a == nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.attempting, a.received = time.Time{}, false

	if err != nil {
		a.lastErr, a.lastErrAt = clip(strings.Join(strings.Fields(err.Error()), " "), maxReason), a.clock()
	}
}

// delivered notes what became of a notification that is no longer being tried.
// The reason is the sender's, which never holds the token.
func (a *activity) delivered(m Message, err error, secrets ...string) {
	if a == nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	done := &outcome{Device: m.Device, Title: clip(m.Title, maxTitle), At: a.clock().UTC().Format(time.RFC3339), OK: err == nil}

	if err != nil {
		done.Reason = clip(scrub(strings.Join(strings.Fields(reasonOf(err)), " "), secrets...), maxReason)
	}

	a.last = done
}

// decided notes what became of an event. It overwrites the last, so a message
// that was queued and then found to be switched off ends as that.
func (a *activity) decided(event, kind, device, printer, code string) {
	if a == nil {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.lastEvent = &decision{Device: device, Event: event, Kind: kind, Printer: clip(printer, maxTitle), Decision: code, At: a.clock().UTC().Format(time.RFC3339)}
}

// reasonOf is what to say of an error that kept a message from being sent.
func reasonOf(err error) string {
	if failed, ok := asSendError(err); ok {
		return failed.Reason
	}

	return err.Error()
}

// forCaller cuts a report down to what one person may see. The last print event
// and the last message name a printer, and say what it did, so each is left out
// unless the person may observe that printer. mayObserve is asked once per
// printer, and is never asked about an entry that is about none.
func (r statusReport) forCaller(mayObserve func(device string) bool) statusReport {
	known := map[string]bool{}
	allowed := func(device string) bool {
		if device == "" {
			return true
		}

		if _, asked := known[device]; !asked {
			known[device] = mayObserve(device)
		}

		return known[device]
	}

	if r.LastEvent != nil && !allowed(r.LastEvent.Device) {
		r.LastEvent = nil
	}

	if r.LastMessage != nil && !allowed(r.LastMessage.Device) {
		r.LastMessage = nil
	}

	return r
}

// report is what the module can say now.
func (a *activity) report(configured bool) statusReport {
	if a == nil {
		return statusReport{Configured: configured}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	out := statusReport{
		Version:    a.version,
		Configured: configured,
		Listening:  !a.attempting.IsZero() && (a.received || a.clock().Sub(a.attempting) >= listenAfter),
		LastError:  a.lastErr,
		Events:     a.events,
	}

	if !a.started.IsZero() {
		out.StartedAt = a.started.UTC().Format(time.RFC3339)
	}

	if !a.lastErrAt.IsZero() {
		out.LastErrorAt = a.lastErrAt.UTC().Format(time.RFC3339)
	}

	if !a.lastEventAt.IsZero() {
		out.LastEventAt = a.lastEventAt.UTC().Format(time.RFC3339)
	}

	if a.last != nil {
		copied := *a.last
		out.LastMessage = &copied
	}

	if a.lastEvent != nil {
		copied := *a.lastEvent
		out.LastEvent = &copied
	}

	return out
}
