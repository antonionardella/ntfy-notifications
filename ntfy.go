package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ntfyClient follows no redirect: the credentials are in the request, and a
// redirect would send them wherever it points. It is the one client that talks
// to the ntfy server, which module.yaml declares as egress through ntfy_url.
//
//nolint:gochecknoglobals // one client for the process, so connections are reused.
var ntfyClient = noRedirects(&http.Client{Timeout: 15 * time.Second})

func noRedirects(c *http.Client) *http.Client {
	clone := *c
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &clone
}

// Target is where a message goes and how to sign in there.
type Target struct {
	Server, Topic, Token string
}

// target is the Target the settings describe.
func (s Settings) target() Target {
	return Target{Server: s.server(), Topic: s.Topic, Token: s.Token}
}

// signedIn says whether the target carries credentials.
func (t Target) signedIn() bool { return t.Token != "" }

// secrets are the values a reason must never repeat. The topic is not one: it is
// on the page, and a reason that names it is easier to read.
func (t Target) secrets() []string {
	return []string{t.Token}
}

// ntfy publishes messages to a ntfy server.
type ntfy struct {
	client *http.Client
}

// sendError is a message that was not sent. Temporary says whether asking
// again can work. Reason is safe to show and to log: it never holds a
// credential or the topic. Status is the HTTP status, or zero when there was no
// answer.
type sendError struct {
	Temporary bool
	Reason    string
	Status    int
}

func (e *sendError) Error() string { return "ntfy: " + e.Reason }

// Send publishes one message. A message with a picture that the server will not
// take as an attachment goes without it: a missing picture never costs a
// notification.
func (n *ntfy) Send(ctx context.Context, t Target, m Message) error {
	if len(m.Image) == 0 {
		return n.publish(ctx, t, m)
	}

	err := n.publish(ctx, t, m)

	if failed, ok := errors.AsType[*sendError](err); ok && pictureRefused(failed.Status) {
		m.Image, m.ImageType = nil, ""

		return n.publish(ctx, t, m)
	}

	return err
}

// asSendError is the sender's own error inside err, if it is one.
func asSendError(err error) (*sendError, bool) { return errors.AsType[*sendError](err) }

// pictureRefused says whether a status means the server will not take this
// attachment, as opposed to the message: attachments switched off, too large,
// or no room left for them. Signing in and the address are not in it, because
// the same message without a picture would fail the same way.
func pictureRefused(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge ||
		status == http.StatusInsufficientStorage
}

// publish makes the request for a message and sends it once.
func (n *ntfy) publish(ctx context.Context, t Target, m Message) error {
	req, err := newRequest(ctx, t, m)
	if err != nil {
		return &sendError{Reason: "the request could not be built"}
	}

	resp, err := n.client.Do(req)
	if err != nil {
		reason := err.Error()

		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			reason = urlErr.Err.Error()
		}

		return &sendError{Temporary: true, Reason: "could not reach ntfy at " + hostOf(t.Server) + ": " + scrub(reason, t.secrets()...)}
	}

	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))

	return answerOf(resp.StatusCode, body, t)
}

// newRequest builds the request. Text goes as JSON to the server's root, which
// carries any text as it is. A picture goes as the body of a PUT to the topic,
// with the text in the query, because the body is the file.
func newRequest(ctx context.Context, t Target, m Message) (*http.Request, error) {
	var (
		req *http.Request
		err error
	)

	if len(m.Image) == 0 {
		payload := map[string]any{"topic": t.Topic, "title": m.Title, "message": m.Body, "priority": m.Priority}
		if len(m.Tags) > 0 {
			payload["tags"] = m.Tags
		}

		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return nil, marshalErr
		}

		if req, err = http.NewRequestWithContext(ctx, http.MethodPost, t.Server+"/", bytes.NewReader(encoded)); err != nil {
			return nil, err
		}

		req.Header.Set("Content-Type", "application/json")
	} else {
		query := url.Values{
			"title":    {m.Title},
			"message":  {m.Body},
			"priority": {strconv.Itoa(m.Priority)},
			"filename": {pictureName(m.ImageType)},
		}
		if len(m.Tags) > 0 {
			query.Set("tags", strings.Join(m.Tags, ","))
		}

		address := t.Server + "/" + url.PathEscape(t.Topic) + "?" + query.Encode()
		if req, err = http.NewRequestWithContext(ctx, http.MethodPut, address, bytes.NewReader(m.Image)); err != nil {
			return nil, err
		}

		req.Header.Set("Content-Type", m.ImageType)
	}

	if t.Token != "" {
		req.Header.Set("Authorization", "Bearer "+t.Token)
	}

	return req, nil
}

// hostOf is the host of an address, so a reason can say where it tried. The
// address is on the page, and no secret.
func hostOf(address string) string {
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		return parsed.Host
	}

	return "the server"
}

func pictureName(mediaType string) string {
	if mediaType == "image/png" {
		return "picture.png"
	}

	return "picture.jpg"
}

// answerOf says what a response means for the message.
func answerOf(status int, body []byte, t Target) error {
	switch {
	case status == http.StatusOK:
		return nil
	case status == http.StatusTooManyRequests || status >= 500:
		return &sendError{Temporary: true, Status: status, Reason: fmt.Sprintf("ntfy is not taking messages now (HTTP %d)%s", status, detailOf(body, t))}
	case status >= 300 && status < 400:
		return &sendError{Status: status, Reason: fmt.Sprintf("ntfy redirected the request (HTTP %d), which is not followed: write the address the server answers on, usually with https://", status)}
	case status == http.StatusUnauthorized:
		return &sendError{Status: status, Reason: "ntfy does not accept the access token (HTTP 401): check that it is a current token of an account that may write to the topic" + detailOf(body, t)}
	case status == http.StatusForbidden && !t.signedIn():
		// ntfy answers 403, and not 401, to a request with no credentials for a
		// topic that is not open.
		return &sendError{Status: status, Reason: "ntfy requires signing in to publish to this topic (HTTP 403): add an access token" + detailOf(body, t)}
	case status == http.StatusForbidden:
		return &sendError{Status: status, Reason: "ntfy does not let this account publish to the topic (HTTP 403): check the topic and what the account may write" + detailOf(body, t)}
	case status == http.StatusNotFound:
		return &sendError{Status: status, Reason: "ntfy has nothing at this address (HTTP 404): check the server address" + detailOf(body, t)}
	default:
		return &sendError{Status: status, Reason: fmt.Sprintf("ntfy refused the message (HTTP %d)%s", status, detailOf(body, t))}
	}
}

// detailOf is what ntfy says about a refusal, as ": text", or nothing. It is
// for a person to read, so a body that is not ntfy's error is no detail, and
// the credentials are taken out in case a message ever holds them.
func detailOf(body []byte, t Target) string {
	var problem struct {
		Error string `json:"error"`
	}

	if json.Unmarshal(body, &problem) != nil || problem.Error == "" {
		return ""
	}

	return ": " + clip(scrub(strings.Join(strings.Fields(problem.Error), " "), t.secrets()...), 200)
}

// scrub takes the credentials out of text that came from outside, so a reason
// can be logged and shown.
func scrub(text string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "…")
		}
	}

	return text
}
