package main

// Tests against a real ntfy server. They are skipped unless the servers are
// named, so `go test ./...` needs none. To run them, start up to three servers
// (see the README, "Testing against a real server") and set:
//
//	NTFY_IT_OPEN    an open server that has attachments on
//	NTFY_IT_AUTH    a server that denies all access by default, where the token
//	                below may read and write the topic "printalerts"
//	NTFY_IT_TOKEN   an access token of such an account
//	NTFY_IT_NOATT   a server with attachments off (the default of a self-hosted one)

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// published is a message as ntfy lists it.
type published struct {
	Event      string   `json:"event"`
	Title      string   `json:"title"`
	Message    string   `json:"message"`
	Priority   int      `json:"priority"`
	Tags       []string `json:"tags"`
	Attachment *struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Size int    `json:"size"`
		URL  string `json:"url"`
	} `json:"attachment"`
}

func realServer(t *testing.T, env string) string {
	t.Helper()

	address := os.Getenv(env)
	if address == "" {
		t.Skipf("%s is not set: no real ntfy server to test against", env)
	}

	return strings.TrimRight(address, "/")
}

// poll reads what a topic holds.
func poll(t *testing.T, server, topic, authorization string) []published {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server+"/"+topic+"/json?poll=1&since=all", nil)
	if err != nil {
		t.Fatal(err)
	}

	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	var out []published

	for line := range strings.SplitSeq(strings.TrimSpace(string(body)), "\n") {
		var message published
		if json.Unmarshal([]byte(line), &message) == nil && message.Event == "message" {
			out = append(out, message)
		}
	}

	return out
}

func samplePNG(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func uniqueTopic(name string) string {
	return "it-" + name + "-" + time.Now().Format("150405.000000")[7:]
}

func TestRealServerTakesTextAsWritten(t *testing.T) {
	server := realServer(t, "NTFY_IT_OPEN")
	topic := uniqueTopic("text")

	m := Message{
		Title: "Küche „Core One“: ✅ fertig 日本", Body: "Würfel_ü.bgcode\n🎉 1h 23m\n\"quoted\" & <tag> {x}",
		Priority: 4, Tags: []string{"white_check_mark", "printer"},
	}
	if err := sender().Send(context.Background(), Target{Server: server, Topic: topic}, m); err != nil {
		t.Fatal(err)
	}

	got := poll(t, server, topic, "")
	if len(got) != 1 {
		t.Fatalf("%d messages: %+v", len(got), got)
	}

	if got[0].Title != m.Title || got[0].Message != m.Body || got[0].Priority != 4 || strings.Join(got[0].Tags, ",") != "white_check_mark,printer" {
		t.Errorf("%+v", got[0])
	}
}

func TestRealServerTakesAPictureAsAnAttachment(t *testing.T) {
	server := realServer(t, "NTFY_IT_OPEN")
	topic := uniqueTopic("pic")
	picture := samplePNG(t)

	m := Message{
		Title: "Küche: ✅ done", Body: "benchy.bgcode\nline two & more", Priority: 3, Tags: []string{"tada"},
		Image: picture, ImageType: "image/png",
	}
	if err := sender().Send(context.Background(), Target{Server: server, Topic: topic}, m); err != nil {
		t.Fatal(err)
	}

	got := poll(t, server, topic, "")
	if len(got) != 1 || got[0].Attachment == nil {
		t.Fatalf("messages %+v", got)
	}

	a := got[0]
	if a.Title != m.Title || a.Message != m.Body || a.Priority != 3 || len(a.Tags) != 1 || a.Tags[0] != "tada" {
		t.Errorf("text did not arrive with the picture: %+v", a)
	}

	if a.Attachment.Name != "picture.png" || a.Attachment.Size != len(picture) {
		t.Errorf("attachment %+v, want picture.png of %d bytes", *a.Attachment, len(picture))
	}

	resp, err := http.Get(a.Attachment.URL)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if !bytes.Equal(body, picture) {
		t.Errorf("the attachment is %d bytes and not the picture sent (%d)", len(body), len(picture))
	}
}

// A self-hosted server has attachments off unless it was set up for them, and
// the message must still arrive.
func TestRealServerWithoutAttachmentsGetsTheTextAlone(t *testing.T) {
	server := realServer(t, "NTFY_IT_NOATT")
	topic := uniqueTopic("noatt")

	m := Message{Title: "t ✅", Body: "b\nc", Priority: 3, Tags: []string{"x"}, Image: samplePNG(t), ImageType: "image/png"}
	if err := sender().Send(context.Background(), Target{Server: server, Topic: topic}, m); err != nil {
		t.Fatalf("the message was lost with its picture: %v", err)
	}

	got := poll(t, server, topic, "")
	if len(got) != 1 || got[0].Attachment != nil || got[0].Title != m.Title || got[0].Message != m.Body {
		t.Fatalf("%+v", got)
	}
}

func TestRealServerThatNeedsSigningIn(t *testing.T) {
	server := realServer(t, "NTFY_IT_AUTH")

	token := os.Getenv("NTFY_IT_TOKEN")
	if token == "" {
		t.Skip("NTFY_IT_TOKEN is not set")
	}

	m := Message{Title: "auth ✅", Body: "b", Priority: 3}
	send := func(to Target) error { return sender().Send(context.Background(), to, m) }

	// ntfy answers a request with no credentials for a protected topic with 403,
	// and one with a token it does not know with 401.
	anonymous := send(Target{Server: server, Topic: "printalerts"})
	if failed := sendErr(t, anonymous); failed.Temporary || failed.Status != http.StatusForbidden || !strings.Contains(failed.Reason, "signing in") {
		t.Errorf("no token: %+v", failed)
	}

	wrong := send(Target{Server: server, Topic: "printalerts", Token: "tk_notatokenofthisserver0000000000"})
	if failed := sendErr(t, wrong); failed.Temporary || failed.Status != http.StatusUnauthorized || !strings.Contains(failed.Reason, "access token") {
		t.Errorf("wrong token: %+v", failed)
	}

	if err := send(Target{Server: server, Topic: "printalerts", Token: token}); err != nil {
		t.Errorf("token: %v", err)
	}

	// The account may not write to another topic.
	other := send(Target{Server: server, Topic: "somebody-elses", Token: token})
	if failed := sendErr(t, other); failed.Temporary || failed.Status != http.StatusForbidden || !strings.Contains(failed.Reason, "topic") {
		t.Errorf("a topic the account may not write: %+v", failed)
	}

	// A picture is checked the same way, and a refused sign-in is not mistaken for
	// a refused attachment.
	pic := m
	pic.Image, pic.ImageType = samplePNG(t), "image/png"

	if err := sender().Send(context.Background(), Target{Server: server, Topic: "printalerts", Token: token}, pic); err != nil {
		t.Errorf("a picture with a token: %v", err)
	}

	if failed := sendErr(t, sender().Send(context.Background(), Target{Server: server, Topic: "printalerts"}, pic)); failed.Status != http.StatusForbidden {
		t.Errorf("a picture with no token: %+v", failed)
	}

	got := poll(t, server, "printalerts", "Bearer "+token)
	if len(got) < 2 {
		t.Errorf("%d messages arrived, want at least the 2 accepted", len(got))
	}
}

// The route behind the page's "Send a test message" button, with the real sender
// and a real server: what the page receives when ntfy takes the message, and
// when it does not.
func TestRealServerTestRouteSaysWhyItFailed(t *testing.T) {
	server := realServer(t, "NTFY_IT_AUTH")

	token := os.Getenv("NTFY_IT_TOKEN")
	if token == "" {
		t.Skip("NTFY_IT_TOKEN is not set")
	}

	try := func(topic, accessToken string) *httptest.ResponseRecorder {
		s := Settings{Server: server, Topic: topic, Token: accessToken, Rules: defaultRules()}
		use(t, s)

		return call(t, func(ctx context.Context, m Message) error {
			return sender().Send(ctx, s.target(), m)
		}, http.MethodPost, "/test")
	}

	if rec := try("printalerts", token); rec.Code != http.StatusOK {
		t.Fatalf("a good token and topic: %d %s", rec.Code, rec.Body.String())
	}

	for name, c := range map[string]struct {
		topic, token, want string
	}{
		"a token the server does not know": {"printalerts", "tk_notatokenofthisserver0000000000", "does not accept the access token (HTTP 401)"},
		"no token on a protected topic":    {"printalerts", "", "requires signing in"},
		"a topic the account may not use":  {"not-mine", token, "does not let this account publish to the topic (HTTP 403)"},
	} {
		rec := try(c.topic, c.token)
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want the reason %q", name, rec.Code, rec.Body.String(), c.want)
		}

		if strings.Contains(rec.Body.String(), token) {
			t.Errorf("%s: the answer holds the token", name)
		}
	}
}
