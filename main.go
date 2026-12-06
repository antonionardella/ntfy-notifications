// Command ntfy-notifications is a Prusa Connect module that is this process
// and nothing else. It follows the print events of the printers the host lets
// it observe and tells a person about them with ntfy.
//
// # The routes
//
//	POST /test   sends one message, so a person can tell the credentials work
//
// The paths are relative to the mount, so a caller reaches them under
// /api/v1/modules/com.github.aux.antonionardella.ntfy-notifications/. The host
// decides who may call them. This process checks no permission.
//
// # Settings
//
// settings.go reads them and module.yaml declares them: the ntfy
// credentials (secrets), a notify, priority and sound key for each kind of
// message, and the printers nobody is told about. Nothing here reads an
// environment variable.
//
// # Errors
//
// faults.go lists every error code of this module.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync/atomic"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/extension"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// What this child reports when the host asks it what it is. The name is the
// manifest's, and the host holds the two to each other.
const (
	name    = "ntfy-notifications"
	release = extension.Version("0.1.4")
)

// held is the settings this module is running on. It is an atomic value because
// plugin.configure is answered on the wire goroutine and the routes are served
// on others.
//
//nolint:gochecknoglobals // the one piece of state this module has.
var held atomic.Pointer[Settings]

// settings is what this module is running on: what the host sent, or nothing,
// which sends nothing.
func settings() Settings {
	if current := held.Load(); current != nil {
		return *current
	}

	return Settings{}
}

// openAPI is the fragment describing the routes, with every path relative to
// the mount.
//
//go:embed openapi.json
var openAPI []byte

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

// run writes the handshake line and then serves frames until the host closes
// the channel.
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	line, err := wire.Handshake{
		Protocol: wire.ProtocolMajor,
		MinMinor: wire.MinMinor,
		MaxMinor: wire.MaxMinor,
		Address:  wire.StdioAddress,
	}.Line()
	if err != nil {
		return fmt.Errorf("render the handshake: %w", err)
	}

	if _, err = os.Stdout.WriteString(line); err != nil {
		return fmt.Errorf("write the handshake: %w", err)
	}

	sender := &ntfy{client: ntfyClient}
	send := func(ctx context.Context, m Message) error {
		current := settings()
		if !current.configured() {
			return errors.New("ntfy is not set up")
		}

		return sender.Send(ctx, current.target(), m)
	}

	serves := wirerpc.Methods{}

	conn, err := wirerpc.NewConn(stdio{}, wirerpc.Options{
		Role:    wirerpc.RoleChild,
		Methods: serves,
	})
	if err != nil {
		return fmt.Errorf("build the session: %w", err)
	}

	devices := deviceapi.NewClient(conn)
	pictures := &connectAPI{client: connectClient}

	// What the page's status shows: whether print events arrive, and what
	// became of the last message.
	act := newActivity()
	act.version = fmt.Sprint(release)

	// What the per-type tests reach: the printers, the print each last had, and
	// the two kinds of picture. A test runs for a person, so the printers and
	// prints are asked for as that person (see withPrincipal): a printer they
	// cannot observe is neither in the message nor in the answer. The follower
	// below asks for none, and so as the module itself, which is whom the
	// events it follows belong to.
	kit := testKit{
		printers: func(ctx context.Context, most int) ([]testPrinter, error) {
			return collectPrinters(ctx, most, func(ctx context.Context, offset, limit int) ([]testPrinter, int, error) {
				page, err := devices.List(ctx, deviceapi.ListParams{Limit: limit, Offset: offset, Principal: principalOf(ctx)})
				if err != nil {
					return nil, 0, err
				}

				out := make([]testPrinter, 0, len(page.Items))
				for _, d := range page.Items {
					out = append(out, testPrinter{ID: d.ID, Name: d.Name, Serial: d.Serial, Away: !d.Connected})
				}

				return out, page.Total, nil
			})
		},
		lastPrint: func(ctx context.Context, id string) (testPrint, bool) {
			jobs, err := devices.Jobs(ctx, deviceapi.JobsParams{ID: id, Principal: principalOf(ctx)})
			if err != nil {
				return testPrint{}, false
			}

			return lastPrintOf(jobs)
		},
		thumbnail: pictures.Thumbnail,
		snapshot:  pictures.Snapshot,
		status:    func() statusReport { return act.report(settings().configured()) },
		observable: func(ctx context.Context, principal, device string) bool {
			_, err := devices.Get(ctx, deviceapi.GetParams{ID: device, Principal: principal})

			return err == nil
		},
	}

	maps.Copy(serves, methods(send, kit))

	// The pid is here because the host's log is the only place a person sees
	// this process. Nothing on the wire carries it.
	fmt.Fprintf(os.Stderr, "%s %s is serving on stdio as pid %d\n", name, release, os.Getpid())

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	box := newOutbox(send, log)
	box.done = func(m Message, err error) { act.delivered(m, err, settings().target().secrets()...) }

	events := &follower{
		log: log,
		act: act,
		subscribe: func(ctx context.Context, p busapi.SubscribeParams, on func(busapi.Window) error) error {
			return busapi.Subscribe(ctx, conn, p, on)
		},
		lookup: func(ctx context.Context, id string) (string, string, error) {
			device, err := devices.Get(ctx, deviceapi.GetParams{ID: id})

			return device.Name, device.Serial, err
		},
		put: box.Put,
		// What the printer is printing, from the host's record: it answers for a
		// printer that has gone off.
		current: func(ctx context.Context, id string) (string, float64, bool) {
			jobs, err := devices.Jobs(ctx, deviceapi.JobsParams{ID: id})
			if err != nil || jobs.Current == nil {
				return "", 0, false
			}

			return jobs.Current.DisplayName, jobs.Current.Progress, true
		},
		// Pictures come from Prusa Connect's own HTTP API, with a read-only token.
		thumbnail: pictures.Thumbnail,
		snapshot:  pictures.Snapshot,
	}

	go box.Run(ctx)
	go events.Run(ctx)

	if err = conn.Serve(ctx); err != nil {
		return fmt.Errorf("serve: %w", err)
	}

	return nil
}

// methods is the lifecycle set every child answers, plus the one call that
// carries this module's own HTTP surface.
func methods(send func(context.Context, Message) error, kit testKit) wirerpc.Methods {
	return wirerpc.Methods{
		wirerpc.MethodInfo: func(context.Context, wirerpc.Call) (any, error) {
			return routesapi.Describe(
				wirerpc.Info{
					Name:     name,
					Version:  release,
					Contract: wirerpc.Contract,
					// Naming the call is what asks the host for the settings. A
					// module that names none is never configured.
					Serves: []wirerpc.Method{wirerpc.MethodConfigure},
				}, openAPI)
		},
		// The settings the host merged from module.yaml's defaults and this
		// instance's config block, sent once before the first request.
		wirerpc.MethodConfigure: wirerpc.Configure(func(_ context.Context, sent Settings) error {
			if err := sent.validate(); err != nil {
				return err
			}

			if !sent.configured() {
				fmt.Fprintf(os.Stderr, "%s: ntfy_topic is not set, so no message is sent\n", name)
			}

			held.Store(&sent)

			return nil
		}),
		wirerpc.MethodShutdown: func(context.Context, wirerpc.Call) (any, error) {
			fmt.Fprintf(os.Stderr, "%s was asked to stop\n", name)

			return nil, nil
		},
		routesapi.MethodServe: routesapi.Serve(routes(send, kit)),
	}
}

// routes is the surface this module serves. The paths carry no prefix: /test
// here is /api/v1/modules/com.github.aux.antonionardella.ntfy-notifications/test to
// a caller.
func routes(send func(context.Context, Message) error, kit testKit) http.Handler {
	mux := http.NewServeMux()

	// What the module can say about itself, so the page can show why nothing
	// arrives: whether the host delivers print events, and what became of the
	// last message. It reads no setting and sends nothing.
	//
	// It names printers and says what they did, so it answers each person only
	// about the printers they may observe, which the host says when asked as them.
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		report := statusReport{Configured: settings().configured()}
		if kit.status != nil {
			report = kit.status()
		}

		principal := routesapi.PrincipalOf(r)

		answer(w, http.StatusOK, report.forCaller(func(device string) bool {
			return kit.observable != nil && kit.observable(r.Context(), principal, device)
		}))
	})

	mux.HandleFunc("POST /test", func(w http.ResponseWriter, r *http.Request) {
		if !settings().configured() {
			refuse(w, r, NotConfigured.New("ntfy_topic is not set"))

			return
		}

		// The body is optional. Without a kind this is the plain account test.
		var ask struct {
			Kind string `json:"kind"`
		}

		if r.Body != nil {
			body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
			if err == nil && len(bytes.TrimSpace(body)) > 0 {
				err = json.Unmarshal(body, &ask)
			}

			if err != nil {
				refuse(w, r, BadRequest.New("the request body is not the JSON this route takes"))

				return
			}
		}

		message := Message{
			Title:    "ntfy Notifications: test",
			Body:     "If you can read this, notifications from Prusa Connect work.",
			Priority: 3,
		}
		report := testReport{Picture: imageNone}

		s := settings()

		if ask.Kind != "" {
			if !slices.Contains(kinds, ask.Kind) {
				refuse(w, r, UnknownKind.New("no message of type "+ask.Kind).With(fault.StringParam("kind", ask.Kind)))

				return
			}
		}

		// The pictures have their own budget, and the send its own time after
		// them, so a camera that is down cannot leave the send with none.
		if ask.Kind != "" {
			composing, stop := context.WithTimeout(withPrincipal(r.Context(), routesapi.PrincipalOf(r)), 30*time.Second)
			message, report = kit.compose(composing, s, ask.Kind, time.Now())

			stop()
		}

		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		if err := send(ctx, message); err != nil {
			// The reason is in the message as well as in a field, because a page
			// that shows the message alone must still say why.
			reason := "the message could not be sent: " + scrub(err.Error(), s.target().secrets()...)
			if failed, ok := errors.AsType[*sendError](err); ok {
				reason = failed.Reason
			}

			fmt.Fprintf(os.Stderr, "%s: the test message was not sent: %s\n", name, reason)
			refuse(w, r, SendFailed.New("ntfy did not take the test message: "+reason).With(fault.StringParam("reason", reason)))

			return
		}

		answer(w, http.StatusOK, map[string]any{
			"sent":            true,
			"printer":         report.Printer,
			"picture":         report.Picture,
			"picture_problem": report.Problem,
		})
	})

	// Everything else is this module's own refusal. It carries the code from
	// faults.go and names the path.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, RouteNotFound.
			New("this module serves no route at "+r.URL.Path).
			With(fault.StringParam("path", r.URL.Path)))
	})

	return mux
}

// answer writes one JSON body.
func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(body)
}

// stdio is the pair the host handed over. Close shuts the reading half, which
// is what ends a session whose host has gone quiet.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }
