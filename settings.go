package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // so a zone name loads where there are no zone files: Windows, a minimal container
	"unicode"
)

// kinds are the things that can be told about a print, in the order the
// settings list them. Each has six keys: notify_<kind>, priority_<kind>,
// tags_<kind>, title_<kind>, body_<kind> and image_<kind>.
var kinds = []string{"started", "finished", "failed", "cancelled", "attention", "lost"}

// ntfy's priorities: 1 is min, 3 default and 5 max.
const (
	minPriority = 1
	maxPriority = 5
)

// defaultServer is the public ntfy server, used when ntfy_url is left as it
// comes.
const defaultServer = "https://ntfy.sh"

var (
	// topicPattern is what ntfy allows in a topic name.
	topicPattern = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)
	// ntfyTagPattern is one tag: an emoji short code such as white_check_mark or
	// a plain word. ntfy takes more, but a tag that is not this shape is
	// almost always a typo.
	ntfyTagPattern = regexp.MustCompile(`^[A-Za-z0-9_+-]{1,32}$`)
)

// maxTags is how many tags one message may carry.
const maxTags = 8

// Pictures a message can carry.
const (
	imageNone      = "none"
	imageThumbnail = "thumbnail"
	imageCamera    = "camera"
)

// Rule is what to do about one kind of event.
type Rule struct {
	On       bool
	Priority int
	// Tags is a comma-separated list of ntfy tags. A tag that is an emoji
	// short code is shown as that emoji in front of the title.
	Tags string
	// Title and Body are templates, see template.go.
	Title, Body string
	// Image is none, thumbnail (of the print file) or camera.
	Image string
}

// Settings is what an operator writes under this instance's config block. The
// host merges it over the defaults module.yaml declares and sends the result on
// plugin.configure. The zero value sends nothing.
type Settings struct {
	// Server is the address of the ntfy server, without a topic.
	Server string
	// Topic is where messages go.
	Topic string
	// Token is an ntfy access token, for a server or topic that needs signing
	// in. Empty is none.
	Token string
	Rules map[string]Rule
	// Muted are the serials of printers nobody is told about.
	Muted map[string]bool
	// ConnectURL and ConnectToken are how the module asks Prusa Connect for a
	// picture: the server's address, and an API token.
	ConnectURL, ConnectToken string
	// Cameras is the camera chosen for a printer, by serial.
	Cameras map[string]string
	// Timezone is the zone {started} and {ended} are written in, such as
	// Europe/Berlin. Empty is the zone the module runs in, which on a server
	// is often UTC.
	Timezone string
}

// location is the zone to write times in. The name was checked by validate; one
// that cannot be loaded falls back to UTC rather than stopping a message.
func (s Settings) location() *time.Location {
	if s.Timezone == "" {
		return time.Local
	}

	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.UTC
	}

	return loc
}

// connectPorts are the ports the manifest lets the module connect to for
// connect_url, and ntfyPorts those for ntfy_url. A test holds both lists to
// module.yaml and to the page.
//
//nolint:gochecknoglobals // fixed lists.
var (
	connectPorts = []int{80, 443, 8080, 8443}
	ntfyPorts    = []int{80, 443, 2586, 8080, 8443}
)

// defaultRules is what a kind does when nobody says otherwise. The manifest
// declares the same values, and a test holds the two together.
func defaultRules() map[string]Rule {
	return map[string]Rule{
		"started":   {On: true, Priority: 2, Tags: "arrow_forward", Title: "{printer}: print started", Body: "{file}", Image: imageNone},
		"finished":  {On: true, Priority: 3, Tags: "white_check_mark", Title: "{printer}: print finished", Body: "{file}\nPrinted for {time_printed}\n{filament} of filament", Image: imageNone},
		"failed":    {On: true, Priority: 4, Tags: "x", Title: "{printer}: print {outcome}", Body: "{file}\nStopped at {progress}", Image: imageNone},
		"cancelled": {On: false, Priority: 3, Tags: "no_entry_sign", Title: "{printer}: print {outcome}", Body: "{file}\nStopped at {progress}", Image: imageNone},
		"attention": {On: true, Priority: 4, Tags: "warning", Title: "{printer} needs you: {dialog_title}", Body: "{dialog_text}\n{file}", Image: imageNone},
		"lost":      {On: true, Priority: 4, Tags: "rotating_light", Title: "{printer} went offline during a print", Body: "{file}\nLast seen at {progress}", Image: imageNone},
	}
}

// configured says whether there is somewhere to send to. The server has a
// default, so the topic is the one thing that must be set.
func (s Settings) configured() bool { return s.Topic != "" }

func (s Settings) muted(serial string) bool { return serial != "" && s.Muted[serial] }

// server is the address messages go to: the one set, else the public server.
func (s Settings) server() string {
	if s.Server == "" {
		return defaultServer
	}

	return s.Server
}

var (
	// cameraBad is what Connect calls a camera. It goes into a URL path, so
	// the characters that would change the path are refused.
	cameraBad = regexp.MustCompile(`[/\\?#%\x00-\x1f\x7f]`)
)

const (
	maxCameraName = 64
	maxTokenChars = 512
)

// UnmarshalJSON reads the flat keys the host sends. A key that is not one of
// the module's, or a value of the wrong shape, is refused by name, so a typo is
// found at start and not when a print ends.
func (s *Settings) UnmarshalJSON(data []byte) error {
	raw, err := flatten(data)
	if err != nil {
		return err
	}

	*s = Settings{Rules: defaultRules(), Muted: map[string]bool{}, Cameras: map[string]string{}}

	for key, value := range raw {
		value = strings.TrimSpace(value)

		switch key {
		case "ntfy_url":
			s.Server = strings.TrimRight(value, "/")
		case "ntfy_topic":
			s.Topic = value
		case "ntfy_token":
			s.Token = value
		case "connect_url":
			s.ConnectURL = strings.TrimRight(value, "/")
		case "connect_token":
			s.ConnectToken = value
		case "timezone":
			s.Timezone = value
		case "muted_printers":
			for serial := range strings.SplitSeq(value, ",") {
				if serial = strings.TrimSpace(serial); serial != "" {
					s.Muted[serial] = true
				}
			}
		case "cameras":
			if err := s.readCameras(value); err != nil {
				return err
			}
		default:
			if err := s.rule(key, raw[key]); err != nil {
				return err
			}
		}
	}

	return nil
}

// flatten reads the settings as text. The host sends each in the type the
// manifest declares for it, so a bool is true or false and an int is a number;
// every value is read back into the text the settings are written in. Anything
// that is not text, a bool, a number or null is refused by key.
func flatten(data []byte) (map[string]string, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("the settings are not a flat map of values: %w", err)
	}

	out := make(map[string]string, len(raw))

	for key, value := range raw {
		switch typed := value.(type) {
		case nil:
			out[key] = ""
		case string:
			out[key] = typed
		case bool:
			out[key] = strconv.FormatBool(typed)
		case float64:
			out[key] = strconv.FormatFloat(typed, 'f', -1, 64)
		default:
			return nil, fmt.Errorf("%s is not text, a number or true or false", key)
		}
	}

	return out, nil
}

// readCameras reads the camera of each printer: a JSON object of printer serial
// to the camera's name in Prusa Connect. It holds as many printers as there are.
func (s *Settings) readCameras(value string) error {
	if value == "" {
		return nil
	}

	var raw map[string]string
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		return errors.New(`cameras is not a JSON object of printer serial to camera name, such as {"SERIAL":"camera name"}`)
	}

	for serial, name := range raw {
		serial, name = strings.TrimSpace(serial), strings.TrimSpace(name)

		// Two entries that differ only by spaces are one printer given two
		// cameras, and the map's order would pick one at random.
		if _, again := s.Cameras[serial]; again {
			return errors.New("cameras names a printer twice")
		}

		if serial == "" || name == "" {
			return errors.New("cameras needs a printer serial and a camera name for every camera")
		}

		if len([]rune(name)) > maxCameraName || cameraBad.MatchString(name) {
			return fmt.Errorf("a camera name in cameras is not one: up to %d characters, without / ? # %%", maxCameraName)
		}

		s.Cameras[serial] = name
	}

	return nil
}

// rule reads one notify_, priority_, tags_, title_, body_ or image_ key.
func (s *Settings) rule(key, value string) error {
	field, kind, ok := strings.Cut(key, "_")
	if !ok || !isKind(kind) {
		return fmt.Errorf("%q is not a setting of this module", key)
	}

	rule := s.Rules[kind]
	trimmed := strings.TrimSpace(value)

	switch field {
	case "notify":
		on, err := strconv.ParseBool(trimmed)
		if err != nil {
			return fmt.Errorf("%s is %q: write true or false", key, trimmed)
		}

		rule.On = on
	case "priority":
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < minPriority || n > maxPriority {
			return fmt.Errorf("%s is %q: a whole number from %d to %d", key, trimmed, minPriority, maxPriority)
		}

		rule.Priority = n
	case "tags":
		if _, err := parseTags(trimmed); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}

		rule.Tags = trimmed
	case "title":
		rule.Title = trimmed
	case "body":
		// Lines are the point of a body, so only the ends are trimmed.
		rule.Body = trimmed
	case "image":
		if trimmed != imageNone && trimmed != imageThumbnail && trimmed != imageCamera {
			return fmt.Errorf("%s is %q: write none, thumbnail or camera", key, trimmed)
		}

		rule.Image = trimmed
	default:
		return fmt.Errorf("%q is not a setting of this module", key)
	}

	s.Rules[kind] = rule

	return nil
}

// parseTags reads a comma-separated tag list. Empty is no tags. A tag that is
// not a short word is refused by what it should look like, never quoted back.
func parseTags(text string) ([]string, error) {
	var tags []string

	for tag := range strings.SplitSeq(text, ",") {
		if tag = strings.TrimSpace(tag); tag == "" {
			continue
		}

		if !ntfyTagPattern.MatchString(tag) {
			return nil, errors.New("a tag is letters, digits, _, + or -, up to 32 characters, such as white_check_mark")
		}

		tags = append(tags, tag)
	}

	if len(tags) > maxTags {
		return nil, fmt.Errorf("at most %d tags", maxTags)
	}

	return tags, nil
}

func isKind(kind string) bool { return slices.Contains(kinds, kind) }

// validate says whether the module can run on these settings. Empty is valid:
// the module then starts and sends nothing. A message never quotes a credential
// or an address, so none is written to the log.
func (s Settings) validate() error {
	if err := s.validateServer(); err != nil {
		return err
	}

	if s.Topic != "" && !topicPattern.MatchString(s.Topic) {
		return errors.New("ntfy_topic is not a topic name: letters, digits, - and _, up to 64")
	}

	if err := s.validateToken(); err != nil {
		return err
	}

	if err := s.validateConnect(); err != nil {
		return err
	}

	return s.validateRules()
}

// validateServer holds the server address to http or https with a host, on a
// port the manifest lets the module connect to.
func (s Settings) validateServer() error {
	if s.Server == "" {
		return nil
	}

	if err := checkAddress(s.Server, "ntfy_url", true); err != nil {
		return err
	}

	return checkPort(s.Server, "ntfy_url", ntfyPorts)
}

// validateToken holds the access token to what a token is: one word.
func (s Settings) validateToken() error {
	if s.Token != "" && (len(s.Token) > maxTokenChars || strings.ContainsFunc(s.Token, unicode.IsSpace) || strings.ContainsFunc(s.Token, unicode.IsControl)) {
		return errors.New("ntfy_token is not an access token: no spaces, up to 512 characters")
	}

	return nil
}

func (s Settings) validateConnect() error {
	if s.ConnectURL != "" {
		if err := checkAddress(s.ConnectURL, "connect_url", false); err != nil {
			return err
		}

		if err := checkPort(s.ConnectURL, "connect_url", connectPorts); err != nil {
			return err
		}
	}

	if s.Timezone != "" {
		if _, err := time.LoadLocation(s.Timezone); err != nil {
			return errors.New("timezone is not a time zone name such as Europe/Berlin or America/New_York")
		}
	}

	if s.ConnectToken != "" && (len(s.ConnectToken) > maxTokenChars || strings.ContainsFunc(s.ConnectToken, unicode.IsSpace) || strings.ContainsFunc(s.ConnectToken, unicode.IsControl)) {
		return errors.New("connect_token is not an API token: no spaces, up to 512 characters")
	}

	return nil
}

// checkAddress holds an address to http or https with a host and no password,
// query or fragment. A path is allowed only where the server may sit under one.
func checkAddress(address, key string, pathOK bool) error {
	parsed, err := url.Parse(address)
	bad := err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.ContainsAny(address, " \t\r\n") ||
		(!pathOK && parsed.Path != "" && parsed.Path != "/")

	if bad {
		return fmt.Errorf("%s is not an address: http:// or https://, a host, and no password, query or fragment", key)
	}

	return nil
}

// checkPort refuses an address on a port the manifest does not let the module
// connect to. The host would block the connection and every message would fail
// with nothing to say why.
func checkPort(address, key string, allowed []int) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil // checkAddress has said so.
	}

	port := parsed.Port()
	if port == "" {
		port = "80"
		if parsed.Scheme == "https" {
			port = "443"
		}
	}

	number, err := strconv.Atoi(port)
	if err != nil || !slices.Contains(allowed, number) {
		return fmt.Errorf("%s uses a port this extension may not connect to: use one of %s", key, portList(allowed))
	}

	return nil
}

func portList(ports []int) string {
	text := make([]string, len(ports))
	for i, port := range ports {
		text[i] = strconv.Itoa(port)
	}

	return strings.Join(text, ", ")
}

func (s Settings) validateRules() error {
	if s.Rules == nil {
		return nil
	}

	wantsPicture := false

	for _, kind := range kinds {
		rule := s.Rules[kind]

		if strings.TrimSpace(rule.Title) == "" {
			return fmt.Errorf("title_%s cannot be empty", kind)
		}

		if len([]rune(rule.Title)) > maxTitle {
			return fmt.Errorf("title_%s is longer than %d characters", kind, maxTitle)
		}

		if len([]rune(rule.Body)) > maxBody {
			return fmt.Errorf("body_%s is longer than %d characters", kind, maxBody)
		}

		if err := checkTemplate(kind, rule.Title); err != nil {
			return fmt.Errorf("title_%s: %w", kind, err)
		}

		if err := checkTemplate(kind, rule.Body); err != nil {
			return fmt.Errorf("body_%s: %w", kind, err)
		}

		if rule.Image != imageNone {
			if kind == "lost" {
				return errors.New("image_lost must be none: the printer is gone, so there is nothing to take a picture of")
			}

			wantsPicture = rule.On || wantsPicture
		}
	}

	if wantsPicture && (s.ConnectURL == "" || s.ConnectToken == "") {
		return errors.New("a picture needs connect_url and connect_token, so the module can ask Prusa Connect for it")
	}

	return nil
}
