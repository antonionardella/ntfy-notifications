package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// seen is what a fake ntfy server was asked.
type seen struct {
	Method, Path, Query, ContentType, Authorization string
	Body                                            []byte
}

// fakeNtfy answers every request with status and body, and records them.
func fakeNtfy(t *testing.T, answer func(n int, r *http.Request) (int, string)) (*httptest.Server, *[]seen) {
	t.Helper()

	var got []seen

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})

		status, reply := answer(len(got), r)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))

	t.Cleanup(server.Close)

	return server, &got
}

func ok(int, *http.Request) (int, string) { return http.StatusOK, `{"id":"abc","event":"message"}` }

func sender() *ntfy { return &ntfy{client: noRedirects(&http.Client{Timeout: 5 * time.Second})} }

func target(server *httptest.Server) Target {
	return Target{Server: server.URL, Topic: goodTopic}
}

func sendErr(t *testing.T, err error) *sendError {
	t.Helper()

	failed, isSend := errors.AsType[*sendError](err)
	if !isSend {
		t.Fatalf("error %v is not a sendError", err)
	}

	return failed
}

func TestATextMessageIsPostedAsJSONToTheServersRoot(t *testing.T) {
	server, got := fakeNtfy(t, ok)

	err := sender().Send(context.Background(), target(server), Message{
		Title: "Core One: print finished", Body: "benchy.bgcode\nPrinted for 1h 23m", Priority: 3, Tags: []string{"white_check_mark", "printer"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(*got) != 1 {
		t.Fatalf("%d requests", len(*got))
	}

	r := (*got)[0]
	if r.Method != http.MethodPost || r.Path != "/" || r.ContentType != "application/json" || r.Authorization != "" {
		t.Errorf("%+v", r)
	}

	var body struct {
		Topic, Title, Message string
		Priority              int
		Tags                  []string
	}

	if err = json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}

	if body.Topic != goodTopic || body.Title != "Core One: print finished" || body.Message != "benchy.bgcode\nPrinted for 1h 23m" ||
		body.Priority != 3 || strings.Join(body.Tags, ",") != "white_check_mark,printer" {
		t.Errorf("%+v", body)
	}
}

func TestAMessageWithoutTagsSendsNoTagsKey(t *testing.T) {
	server, got := fakeNtfy(t, ok)

	if err := sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3}); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string((*got)[0].Body), "tags") {
		t.Errorf("body %s", (*got)[0].Body)
	}
}

// Text with accents, symbols and emoji reaches the server as it was written:
// the JSON body has no header encoding to get wrong.
func TestNonASCIITextArrivesUnchanged(t *testing.T) {
	server, got := fakeNtfy(t, ok)
	title, body := "Drucker „Küche“ ✅ 日本", "Datei: Würfel_ü.bgcode\n🎉 fertig"

	if err := sender().Send(context.Background(), target(server), Message{Title: title, Body: body, Priority: 3}); err != nil {
		t.Fatal(err)
	}

	var decoded struct{ Title, Message string }
	if err := json.Unmarshal((*got)[0].Body, &decoded); err != nil {
		t.Fatal(err)
	}

	if decoded.Title != title || decoded.Message != body {
		t.Errorf("%q %q", decoded.Title, decoded.Message)
	}
}

func TestATokenIsSentAsABearerAndNothingIsSentWithoutOne(t *testing.T) {
	server, got := fakeNtfy(t, ok)
	to := target(server)

	to.Token = goodToken
	if err := sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3}); err != nil {
		t.Fatal(err)
	}

	to.Token = ""
	if err := sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3}); err != nil {
		t.Fatal(err)
	}

	if (*got)[0].Authorization != "Bearer "+goodToken {
		t.Errorf("token sent as %q", (*got)[0].Authorization)
	}

	if (*got)[1].Authorization != "" {
		t.Errorf("without a token, %q was sent", (*got)[1].Authorization)
	}
}

func TestAServerUnderAPathIsPostedToUnderThatPath(t *testing.T) {
	server, got := fakeNtfy(t, ok)
	to := target(server)
	to.Server += "/ntfy"

	if err := sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3}); err != nil {
		t.Fatal(err)
	}

	if (*got)[0].Path != "/ntfy/" {
		t.Errorf("path %q", (*got)[0].Path)
	}
}

func TestAPictureIsPutToTheTopicWithTheTextInTheQuery(t *testing.T) {
	server, got := fakeNtfy(t, ok)
	picture := []byte("\x89PNG\r\n\x1a\nbinary\x00data")

	err := sender().Send(context.Background(), target(server), Message{
		Title: "Küche: ✅ done", Body: "a b&c=d\nline two", Priority: 4, Tags: []string{"x", "tada"},
		Image: picture, ImageType: "image/png",
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(*got) != 1 {
		t.Fatalf("%d requests", len(*got))
	}

	r := (*got)[0]
	if r.Method != http.MethodPut || r.Path != "/"+goodTopic || r.ContentType != "image/png" || string(r.Body) != string(picture) {
		t.Errorf("%+v", r)
	}

	req := httptest.NewRequest(http.MethodPut, "/?"+r.Query, nil)
	query := req.URL.Query()

	if query.Get("title") != "Küche: ✅ done" || query.Get("message") != "a b&c=d\nline two" || query.Get("priority") != "4" ||
		query.Get("tags") != "x,tada" || query.Get("filename") != "picture.png" {
		t.Errorf("query %v", query)
	}
}

func TestAJPEGPictureIsNamedAsOne(t *testing.T) {
	server, got := fakeNtfy(t, ok)

	err := sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3, Image: []byte("J"), ImageType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains((*got)[0].Query, "filename=picture.jpg") {
		t.Errorf("query %q", (*got)[0].Query)
	}
}

func TestATopicIsEscapedInThePath(t *testing.T) {
	server, got := fakeNtfy(t, ok)
	to := target(server)
	to.Topic = "a b/c?d"

	err := sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3, Image: []byte("J"), ImageType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}

	if (*got)[0].Path != "/a b/c?d" || strings.Contains((*got)[0].Query, "c?d") {
		t.Errorf("path %q query %q", (*got)[0].Path, (*got)[0].Query)
	}
}

// A server that will not take attachments still gets the message.
func TestAMessageGoesWithoutItsPictureWhenTheServerRefusesTheAttachment(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusInsufficientStorage} {
		server, got := fakeNtfy(t, func(n int, _ *http.Request) (int, string) {
			if n == 1 {
				return status, `{"code":40014,"http":400,"error":"attachments not allowed"}`
			}

			return http.StatusOK, `{}`
		})

		err := sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3, Image: []byte("J"), ImageType: "image/jpeg"})
		if err != nil {
			t.Fatalf("status %d: %v", status, err)
		}

		if len(*got) != 2 || (*got)[0].Method != http.MethodPut || (*got)[1].Method != http.MethodPost || strings.Contains(string((*got)[1].Body), "J\"") {
			t.Fatalf("status %d: requests %+v", status, *got)
		}
	}
}

func TestAMessageThatFailsAfterItsPictureWasDroppedReportsTheSecondFailure(t *testing.T) {
	server, got := fakeNtfy(t, func(n int, _ *http.Request) (int, string) {
		if n == 1 {
			return http.StatusBadRequest, `{"error":"no attachments"}`
		}

		return http.StatusUnauthorized, `{}`
	})

	err := sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3, Image: []byte("J"), ImageType: "image/jpeg"})
	if failed := sendErr(t, err); failed.Status != http.StatusUnauthorized || failed.Temporary || len(*got) != 2 {
		t.Errorf("%+v after %d requests", failed, len(*got))
	}
}

// A wrong password fails the same with or without the picture, so the picture is
// not dropped and the message is not sent twice.
func TestARefusedLoginIsNotMistakenForARefusedPicture(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests, http.StatusBadGateway} {
		server, got := fakeNtfy(t, func(int, *http.Request) (int, string) { return status, `{}` })

		err := sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3, Image: []byte("J"), ImageType: "image/jpeg"})
		if err == nil || len(*got) != 1 {
			t.Errorf("status %d: err %v after %d requests", status, err, len(*got))
		}
	}
}

func TestWhatEachAnswerMeans(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		temporary bool
		contains  string
	}{
		{http.StatusUnauthorized, `{"code":40101,"error":"unauthorized"}`, false, "does not accept the access token (HTTP 401)"},
		{http.StatusForbidden, `{"code":40301,"error":"forbidden"}`, false, "requires signing in to publish to this topic (HTTP 403)"},
		{http.StatusNotFound, `<html>nginx</html>`, false, "nothing at this address (HTTP 404)"},
		{http.StatusBadRequest, `{"code":40007,"error":"topic invalid"}`, false, "refused the message (HTTP 400): topic invalid"},
		{http.StatusTooManyRequests, `{"error":"limit reached"}`, true, "not taking messages now (HTTP 429): limit reached"},
		{http.StatusInternalServerError, ``, true, "not taking messages now (HTTP 500)"},
		{http.StatusBadGateway, `<html>bad gateway</html>`, true, "not taking messages now (HTTP 502)"},
		{http.StatusServiceUnavailable, ``, true, "(HTTP 503)"},
		{http.StatusMovedPermanently, ``, false, "redirected the request (HTTP 301), which is not followed"},
		{http.StatusPermanentRedirect, ``, false, "(HTTP 308)"},
		{http.StatusTeapot, ``, false, "refused the message (HTTP 418)"},
	}

	for _, c := range cases {
		server, _ := fakeNtfy(t, func(int, *http.Request) (int, string) { return c.status, c.body })

		failed := sendErr(t, sender().Send(context.Background(), target(server), Message{Title: "t", Body: "b", Priority: 3}))
		if failed.Temporary != c.temporary || !strings.Contains(failed.Reason, c.contains) || failed.Status != c.status {
			t.Errorf("%d: %+v, want temporary %v and %q", c.status, failed, c.temporary, c.contains)
		}
	}
}

// A signed-in account that may not write the topic is told so, and a request with
// no credentials is told to sign in: ntfy answers both with 403.
func TestA403SaysWhetherToSignInOrThatTheAccountMayNotWrite(t *testing.T) {
	for _, to := range []Target{{Token: goodToken}} {
		err := answerOf(http.StatusForbidden, []byte(`{"error":"forbidden"}`), to)
		if got := err.Error(); !strings.Contains(got, "does not let this account publish") || strings.Contains(got, "requires signing in") {
			t.Errorf("%+v: %s", to, got)
		}
	}

	err := answerOf(http.StatusForbidden, []byte(`{"error":"forbidden"}`), Target{Topic: goodTopic})
	if got := err.Error(); !strings.Contains(got, "requires signing in") || !strings.Contains(got, "access token") {
		t.Errorf("no credentials: %s", got)
	}
}

func TestAReasonNeverRepeatsTheToken(t *testing.T) {
	to := Target{Topic: goodTopic, Token: goodToken}

	for _, body := range []string{
		`{"error":"token ` + goodToken + ` is wrong"}`,
		`{"error":"no access with ` + goodToken + ` to the topic"}`,
	} {
		for _, status := range []int{400, 401, 403, 404, 429, 500} {
			err := answerOf(status, []byte(body), to)

			for _, secret := range []string{goodToken} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("status %d: %q repeats %q", status, err, secret)
				}
			}
		}
	}
}

func TestAnErrorBodyThatIsNotNtfysIsNoDetail(t *testing.T) {
	for _, body := range []string{``, `not json`, `{"error":""}`, `[1]`, `{"error":5}`} {
		if got := detailOf([]byte(body), Target{}); got != "" {
			t.Errorf("%q gave detail %q", body, got)
		}
	}
}

func TestALongDetailIsCutShort(t *testing.T) {
	got := detailOf([]byte(`{"error":"`+strings.Repeat("a", 500)+`"}`), Target{})
	if len([]rune(got)) > 210 {
		t.Errorf("%d characters of detail", len([]rune(got)))
	}
}

func TestAServerThatCannotBeReachedIsATemporaryFailureThatSaysWhereItTriedAndNamesNoToken(t *testing.T) {
	server, _ := fakeNtfy(t, ok)
	to := target(server)
	to.Token = goodToken
	server.Close()

	failed := sendErr(t, sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3}))
	if !failed.Temporary || failed.Status != 0 || !strings.Contains(failed.Reason, "could not reach ntfy") {
		t.Errorf("%+v", failed)
	}

	if strings.Contains(failed.Reason, goodToken) || !strings.Contains(failed.Reason, "127.0.0.1") {
		t.Errorf("reason %q: it holds the token, or does not say where it tried", failed.Reason)
	}
}

// The credentials are in the request, so a redirect must not carry them to
// another address.
func TestARedirectIsNotFollowedAndTheCredentialsGoNowhereElse(t *testing.T) {
	elsewhere, hits := fakeNtfy(t, ok)
	redirecting, _ := fakeNtfy(t, func(int, *http.Request) (int, string) { return http.StatusMovedPermanently, `` })

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/", http.StatusMovedPermanently)
	}))
	t.Cleanup(redirect.Close)

	_ = redirecting

	to := target(redirect)
	to.Token = goodToken

	failed := sendErr(t, sender().Send(context.Background(), to, Message{Title: "t", Body: "b", Priority: 3}))
	if failed.Temporary || !strings.Contains(failed.Reason, "redirected") {
		t.Errorf("%+v", failed)
	}

	if len(*hits) != 0 {
		t.Fatalf("the redirect was followed: %+v", *hits)
	}
}

func TestTheRealClientFollowsNoRedirect(t *testing.T) {
	if ntfyClient.CheckRedirect == nil || connectClient.CheckRedirect == nil {
		t.Fatal("a client that is used with credentials follows redirects")
	}

	if err := ntfyClient.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Errorf("%v", err)
	}
}

func TestAMessageStopsWhenItsContextDoes(t *testing.T) {
	release := make(chan struct{})
	server, _ := fakeNtfy(t, func(int, *http.Request) (int, string) {
		<-release

		return http.StatusOK, `{}`
	})

	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	began := time.Now()

	failed := sendErr(t, sender().Send(ctx, target(server), Message{Title: "t", Body: "b", Priority: 3}))
	if !failed.Temporary || time.Since(began) > 2*time.Second {
		t.Errorf("%+v after %v", failed, time.Since(began))
	}
}

func TestTheTargetIsWhatTheSettingsSay(t *testing.T) {
	s, err := valid(t, `{"ntfy_url":"http://ntfy.lan:2586/","ntfy_topic":"`+goodTopic+`","ntfy_token":"`+goodToken+`"}`)
	if err != nil {
		t.Fatal(err)
	}

	want := Target{Server: "http://ntfy.lan:2586", Topic: goodTopic, Token: goodToken}
	if got := s.target(); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}
