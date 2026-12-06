package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/event"
)

// A panic in the follower ends the whole module process: the host starts it
// again, and every print it was told about meanwhile is lost, with the page and
// the test message working fine afterwards. So no event, however odd, may be able
// to cause one. These feed the follower the five events it follows in shapes a
// host should never send and one it might: missing fields, nulls, the wrong
// types, huge text, the wrong outcome, a printer that is gone.

var followed = []string{
	event.TypeDeviceJobStarted, event.TypeDeviceJobSettled, event.TypeDeviceIssuesChanged,
	event.TypeDevicePresenceChanged, event.TypeDeviceDeparted,
}

// someJSON is a random JSON value of a kind the host might get wrong.
func someJSON(r *rand.Rand, depth int) any {
	switch r.IntN(9) {
	case 0:
		return nil
	case 1:
		return r.IntN(1 << 30)
	case 2:
		return r.Float64() * 1e12
	case 3:
		return r.IntN(2) == 0
	case 4:
		return strings.Repeat("é日🎉x", r.IntN(400))
	case 5:
		return ""
	case 6:
		if depth > 2 {
			return nil
		}

		out := make([]any, r.IntN(4))
		for i := range out {
			out[i] = someJSON(r, depth+1)
		}

		return out
	case 7:
		if depth > 2 {
			return nil
		}

		return someObject(r, depth+1, nil)
	default:
		return fmt.Sprintf("v%d", r.IntN(1000))
	}
}

// someObject is an object with some of the keys, each with a value of any kind.
func someObject(r *rand.Rand, depth int, keys []string) map[string]any {
	out := map[string]any{}

	if keys == nil {
		for range r.IntN(6) {
			keys = append(keys, fmt.Sprintf("k%d", r.IntN(20)))
		}
	}

	for _, key := range keys {
		if r.IntN(3) != 0 {
			out[key] = someJSON(r, depth)
		}
	}

	return out
}

var payloadKeys = []string{
	"job_id", "device_job_id", "path", "display_name", "started", "ended", "outcome", "progress",
	"time_printing_s", "time_printing_known", "filament_used_mm", "filament_used_known",
	"device_id", "driver", "connected", "dialog", "title", "text", "kind", "id", "attention",
	"added", "removed", "changed", "issues", "state", "machine_state",
}

func TestTheFollowerSurvivesEventsOfAnyShape(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	rig := newFollower(t)

	for i := range 6000 {
		kind := followed[r.IntN(len(followed))]
		if r.IntN(12) == 0 {
			kind = fmt.Sprintf("com.example.other.%d", r.IntN(5))
		}

		device := []string{"abc", "rig", "", "gone", strings.Repeat("d", 300)}[r.IntN(5)]

		var data json.RawMessage

		switch r.IntN(6) {
		case 0:
			data = nil
		case 1:
			data = json.RawMessage(`null`)
		case 2:
			data = json.RawMessage(`{`) // not even JSON
		case 3:
			data = json.RawMessage(`[1,2,3]`)
		default:
			encoded, err := json.Marshal(someObject(r, 0, payloadKeys[:5+r.IntN(len(payloadKeys)-5)]))
			if err != nil {
				t.Fatal(err)
			}

			data = encoded
		}

		envelope, err := json.Marshal(event.Envelope{Type: kind, Subject: "device:" + device, Data: data})
		if err != nil {
			// A payload that is not JSON cannot be put in an envelope; send the
			// bytes as they would arrive.
			envelope = json.RawMessage(`{"type":"` + kind + `","subject":"device:` + device + `","data":` + string(data) + `}`)
		}

		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("event %d (%s, data %.200s) panicked the follower: %v", i, kind, data, recovered)
				}
			}()

			rig.feed(envelope)
		}()
	}
}

// What a host can send that is not an event at all.
func TestTheFollowerSurvivesWindowsThatAreNotEvents(t *testing.T) {
	rig := newFollower(t)

	for _, raw := range []string{``, `null`, `0`, `"x"`, `[]`, `{}`, `{"type":5}`, `{"type":"x","subject":5}`, `{"subject":"device:"}`, `{"type":"` + event.TypeDeviceJobStarted + `","subject":"nobody"}`, `{"type":"` + event.TypeDeviceJobStarted + `","subject":"device:abc","data":"a string"}`} {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("%q panicked the follower: %v", raw, recovered)
				}
			}()

			rig.feed(json.RawMessage(raw))
		}()
	}
}
