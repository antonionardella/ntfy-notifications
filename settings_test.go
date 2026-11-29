package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/event"
)

const (
	goodTopic = "printer_alerts-7f3a"
	goodToken = "tk_AgQdq7mVBoFD37zQVN29RhuMzNIz2"
)

func parseSettings(t *testing.T, raw string) (Settings, error) {
	t.Helper()

	var s Settings

	err := json.Unmarshal([]byte(raw), &s)

	return s, err
}

// valid reads and validates settings, and says why they are not.
func valid(t *testing.T, raw string) (Settings, error) {
	t.Helper()

	s, err := parseSettings(t, raw)
	if err == nil {
		err = s.validate()
	}

	return s, err
}

func TestEmptySettingsAreValidAndSendNothing(t *testing.T) {
	s, err := valid(t, `{}`)
	if err != nil {
		t.Fatalf("empty settings are refused: %v", err)
	}

	if s.configured() {
		t.Fatal("empty settings count as configured")
	}
}

func TestTheTopicAloneIsEnoughAndTheServerDefaultsToThePublicOne(t *testing.T) {
	s, err := valid(t, `{"ntfy_topic":"`+goodTopic+`"}`)
	if err != nil {
		t.Fatal(err)
	}

	if !s.configured() || s.server() != "https://ntfy.sh" {
		t.Fatalf("configured %v, server %q", s.configured(), s.server())
	}

	target := s.target()
	if target.Server != "https://ntfy.sh" || target.Topic != goodTopic || target.Token != "" {
		t.Errorf("%+v", target)
	}
}

func TestAServerThatIsSetIsUsedWithoutATrailingSlash(t *testing.T) {
	s, err := valid(t, `{"ntfy_url":"https://ntfy.example.com/","ntfy_topic":"`+goodTopic+`"}`)
	if err != nil {
		t.Fatal(err)
	}

	if s.server() != "https://ntfy.example.com" {
		t.Errorf("server %q", s.server())
	}
}

func TestDefaultsAreStartedFinishedAndFailedOn(t *testing.T) {
	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`"}`)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]Rule{
		"started":   {On: true, Priority: 2},
		"finished":  {On: true, Priority: 3},
		"failed":    {On: true, Priority: 4},
		"cancelled": {On: false, Priority: 3},
		"attention": {On: true, Priority: 4},
		"lost":      {On: true, Priority: 4},
	}

	for kind, rule := range want {
		got := s.Rules[kind]
		if got.On != rule.On || got.Priority != rule.Priority {
			t.Errorf("%s: on %v priority %d, want on %v priority %d", kind, got.On, got.Priority, rule.On, rule.Priority)
		}

		if got.Title == "" || got.Body == "" || got.Tags == "" || got.Image != "none" {
			t.Errorf("%s: no default text, tags or picture: %+v", kind, got)
		}
	}
}

func TestEveryKeyIsRead(t *testing.T) {
	s, err := parseSettings(t, `{
		"ntfy_url":"https://ntfy.example.com:8443","ntfy_topic":"`+goodTopic+`","ntfy_token":"`+goodToken+`",
		"notify_started":"false","notify_cancelled":"true",
		"priority_failed":"5","tags_finished":"tada, printer","tags_failed":"",
		"muted_printers":" AAA1 , BBB2 ,,"
	}`)
	if err != nil {
		t.Fatal(err)
	}

	if s.Server != "https://ntfy.example.com:8443" || s.Topic != goodTopic || s.Token != goodToken {
		t.Errorf("server, topic or token not read: %+v", s)
	}

	if s.Rules["started"].On || !s.Rules["cancelled"].On {
		t.Error("notify flags were not read")
	}

	if s.Rules["failed"].Priority != 5 || s.Rules["finished"].Tags != "tada, printer" || s.Rules["failed"].Tags != "" {
		t.Errorf("priority or tags not read: %+v", s.Rules)
	}

	if !s.muted("AAA1") || !s.muted("BBB2") || s.muted("") || s.muted("CCC3") {
		t.Errorf("muted printers wrong: %v", s.Muted)
	}
}

func TestSettingsThatAreRefused(t *testing.T) {
	cases := map[string]string{
		"unknown key":                  `{"ntfy_tokn":"x"}`,
		"the user name key is gone":    `{"ntfy_topic":"t","ntfy_user":"phil"}`,
		"the password key is gone":     `{"ntfy_topic":"t","ntfy_password":"p"}`,
		"not a flat map":               `{"ntfy_topic":["a"]}`,
		"a topic with a space":         `{"ntfy_topic":"my topic"}`,
		"a topic with a slash":         `{"ntfy_topic":"a/b"}`,
		"a topic that is too long":     `{"ntfy_topic":"` + strings.Repeat("a", 65) + `"}`,
		"a token with a space":         `{"ntfy_topic":"t","ntfy_token":"Bearer abc"}`,
		"a token that is far too long": `{"ntfy_topic":"t","ntfy_token":"` + strings.Repeat("a", 513) + `"}`,
		"notify not a bool":            `{"notify_started":"maybe"}`,
		"priority too high":            `{"priority_failed":"6"}`,
		"priority zero":                `{"priority_started":"0"}`,
		"priority negative":            `{"priority_started":"-1"}`,
		"priority not a whole":         `{"priority_failed":"1.5"}`,
		"priority by name":             `{"priority_failed":"high"}`,
		"a tag with a space":           `{"tags_failed":"white check"}`,
		"a tag with a symbol":          `{"tags_failed":"x!"}`,
		"a tag that is long":           `{"tags_failed":"` + strings.Repeat("a", 33) + `"}`,
		"too many tags":                `{"tags_failed":"a,b,c,d,e,f,g,h,i"}`,
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := valid(t, raw); err == nil {
				t.Fatalf("%s was accepted", raw)
			}
		})
	}
}

func TestAnAccessTokenIsOptional(t *testing.T) {
	for name, raw := range map[string]string{
		"nothing": `{"ntfy_topic":"t"}`,
		"a token": `{"ntfy_topic":"t","ntfy_token":"` + goodToken + `"}`,
	} {
		if _, err := valid(t, raw); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheTopicIsKeptAsWritten(t *testing.T) {
	s, err := valid(t, `{"ntfy_topic":"  my-Topic_1  "}`)
	if err != nil || s.Topic != "my-Topic_1" {
		t.Errorf("%q %v", s.Topic, err)
	}
}

func TestTheServerMustBeAnAddressOnAPortTheManifestAllows(t *testing.T) {
	for _, ok := range []string{
		"https://ntfy.sh", "http://ntfy.lan", "http://ntfy.lan:2586", "https://ntfy.lan:8443", "http://10.0.0.5:8080",
		"https://example.com/ntfy", "http://[fd00::1]:80",
	} {
		if _, err := valid(t, `{"ntfy_url":"`+ok+`"}`); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}

	for _, bad := range []string{
		"ntfy.sh", "ftp://ntfy.sh", "https:///x", "https://user:hunter2@ntfy.sh", "https://ntfy.sh/?a=b", "https://ntfy.sh/#x",
		"https://ntfy.sh :443", "http://ntfy.lan:9000", "https://ntfy.lan:22", "http://ntfy.lan:80x",
	} {
		if _, err := valid(t, `{"ntfy_url":"`+bad+`"}`); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestAnErrorAboutACredentialNeverQuotesIt(t *testing.T) {
	for _, raw := range []string{
		`{"ntfy_topic":"t","ntfy_token":"hunter2 with a space"}`,
		`{"ntfy_topic":"hunter2 with a space"}`,
		`{"ntfy_url":"https://user:hunter2@ntfy.sh"}`,
		`{"ntfy_topic":"t","ntfy_token":"hunter2 with a space"}`,
		`{"connect_url":"ftp://user:hunter2@cam.lan/s.jpg"}`,
		`{"connect_url":"http://user:hunter2@127.0.0.1:8080"}`,
		`{"connect_token":"hunter2 with a space"}`,
		`{"tags_failed":"hunter2!"}`,
	} {
		_, err := valid(t, raw)
		if err == nil {
			t.Fatalf("%s accepted", raw)
		}

		if strings.Contains(err.Error(), "hunter2") {
			t.Fatalf("the error quotes a credential: %v", err)
		}
	}
}

func TestTagsAreReadInOrderWithoutBlanks(t *testing.T) {
	got, err := parseTags(" tada , ,printer,warning ")
	if err != nil || strings.Join(got, "|") != "tada|printer|warning" {
		t.Errorf("%v %v", got, err)
	}

	if got, err = parseTags(""); err != nil || len(got) != 0 {
		t.Errorf("empty: %v %v", got, err)
	}
}

func TestTextAndPictureKeysAreRead(t *testing.T) {
	s, err := parseSettings(t, `{
		"title_finished":"Done: {file}","body_finished":"{file}\nTook {time_printed}",
		"image_finished":"camera","title_attention":"{printer}: {dialog_title}",
		"connect_url":"http://127.0.0.1:8080","connect_token":"abc"
	}`)
	if err != nil {
		t.Fatal(err)
	}

	got := s.Rules["finished"]
	if got.Title != "Done: {file}" || got.Body != "{file}\nTook {time_printed}" || got.Image != "camera" {
		t.Errorf("%+v", got)
	}

	if s.Rules["attention"].Title != "{printer}: {dialog_title}" || s.Rules["attention"].Body == "" {
		t.Errorf("a key not written lost its default: %+v", s.Rules["attention"])
	}

	if err = s.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestTextAndPictureSettingsThatAreRefused(t *testing.T) {
	cases := map[string]string{
		"unknown tag in a title":   `{"title_started":"{printer}: {nope}"}`,
		"a tag of another type":    `{"title_started":"{printer} {time_printed}"}`,
		"a stray brace":            `{"body_started":"{file} {"}`,
		"a tag with capitals":      `{"body_started":"{File}"}`,
		"an empty title":           `{"title_started":"  "}`,
		"a title that is too long": `{"title_started":"` + strings.Repeat("a", 251) + `"}`,
		"a message too long":       `{"body_started":"` + strings.Repeat("a", 1025) + `"}`,
		"an unknown picture":       `{"image_started":"gif"}`,
		"a picture for a lost one": `{"image_lost":"camera","connect_url":"http://127.0.0.1:8080","connect_token":"abc"}`,
		"an unknown kind":          `{"title_paused":"x"}`,
		"an unknown field":         `{"colour_started":"x"}`,
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := parseSettings(t, raw)
			if err == nil {
				err = s.validate()
			}

			if err == nil {
				t.Fatalf("%s was accepted", raw)
			}
		})
	}
}

func TestACameraPerPrinterAndTheConnectAddress(t *testing.T) {
	s, err := parseSettings(t, `{
		"connect_url":"http://127.0.0.1:8080/","connect_token":"tok_abcDEF123",
		"cameras":"{\"SER-A\":\"bench-top\",\"SER-B\":\"mk4s cam\"}",
		"image_finished":"thumbnail","image_failed":"camera"
	}`)
	if err != nil {
		t.Fatal(err)
	}

	if err = s.validate(); err != nil {
		t.Fatal(err)
	}

	if s.Cameras["SER-A"] != "bench-top" || s.Cameras["SER-B"] != "mk4s cam" || len(s.Cameras) != 2 {
		t.Errorf("%v", s.Cameras)
	}

	if s.ConnectURL != "http://127.0.0.1:8080" {
		t.Errorf("the address is %q, want it without the trailing slash", s.ConnectURL)
	}

	if s.Rules["finished"].Image != "thumbnail" || s.Rules["failed"].Image != "camera" {
		t.Errorf("%+v", s.Rules)
	}
}

func TestPicturesNeedTheConnectAddressAndToken(t *testing.T) {
	for _, raw := range []string{
		`{"image_finished":"thumbnail"}`,
		`{"image_finished":"camera","connect_url":"http://127.0.0.1:8080"}`,
		`{"image_finished":"camera","connect_token":"abc"}`,
	} {
		s, err := parseSettings(t, raw)
		if err == nil {
			err = s.validate()
		}

		if err == nil {
			t.Errorf("%s was accepted", raw)
		}
	}

	// No picture asked for, so no address is needed, and one may still be given.
	s, err := parseSettings(t, `{"connect_url":"http://127.0.0.1:8080","connect_token":"abc"}`)
	if err == nil {
		err = s.validate()
	}

	if err != nil {
		t.Errorf("an address with no picture asked for: %v", err)
	}
}

func TestCameraAndConnectSettingsThatAreRefused(t *testing.T) {
	cases := map[string]string{
		"cameras that are not JSON":         `{"cameras":"SER-A=bench-top"}`,
		"cameras that are a list":           `{"cameras":"[\"SER-A\"]"}`,
		"a camera that is not a name":       `{"cameras":"{\"SER-A\":5}"}`,
		"a printer with an empty camera":    `{"cameras":"{\"SER-A\":\"\"}"}`,
		"a camera for an empty serial":      `{"cameras":"{\"\":\"bench-top\"}"}`,
		"a printer named twice with spaces": `{"cameras":"{\" A \":\"x\",\"A\":\"y\"}"}`,
		"a slash in a camera name":          `{"cameras":"{\"A\":\"a/b\"}"}`,
		"a camera name that is long":        `{"cameras":"{\"A\":\"` + strings.Repeat("a", 65) + `\"}"}`,
		"the old numbered camera settings":  `{"camera1_printer":"A","camera1_name":"x"}`,
		"a scheme that is not http":         `{"connect_url":"ftp://127.0.0.1"}`,
		"no host":                           `{"connect_url":"http:///x"}`,
		"a password in the address":         `{"connect_url":"http://user:hunter2@127.0.0.1:8080"}`,
		"a query in the address":            `{"connect_url":"http://127.0.0.1:8080/?a=b"}`,
		"a space in the address":            `{"connect_url":"http://127.0.0.1 :8080"}`,
		"a token with a space":              `{"connect_token":"a b"}`,
		"a token that is far too long":      `{"connect_token":"` + strings.Repeat("a", 513) + `"}`,
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := parseSettings(t, raw)
			if err == nil {
				err = s.validate()
			}

			if err == nil {
				t.Fatalf("%s was accepted", raw)
			}
		})
	}
}

func TestAnErrorAboutTheAddressOrTokenNeverQuotesThem(t *testing.T) {
	for _, raw := range []string{
		`{"connect_url":"ftp://user:hunter2@cam.lan/s.jpg"}`,
		`{"connect_url":"http://user:hunter2@127.0.0.1:8080"}`,
		`{"connect_token":"hunter2 with a space"}`,
	} {
		s, err := parseSettings(t, raw)
		if err == nil {
			err = s.validate()
		}

		if err == nil {
			t.Fatalf("%s accepted", raw)
		}

		if strings.Contains(err.Error(), "hunter2") {
			t.Fatalf("the error quotes a credential: %v", err)
		}
	}
}

func TestASwitchedOffMessageNeedsNoConnectAddressForItsPicture(t *testing.T) {
	s, err := parseSettings(t, `{"notify_finished":"false","image_finished":"thumbnail"}`)
	if err == nil {
		err = s.validate()
	}

	if err != nil {
		t.Fatalf("a picture on a message that is off was refused: %v", err)
	}
}

// The host sends a setting in the type the manifest declares for it: a bool as
// true or false, an int as a number. Found by running the module on a real host.
func TestTypedValuesFromTheHostAreRead(t *testing.T) {
	s, err := parseSettings(t, `{
		"ntfy_topic":"`+goodTopic+`",
		"notify_started":false,"notify_cancelled":true,
		"priority_failed":1,"priority_started":5,
		"tags_finished":"tada,printer","connect_url":null
	}`)
	if err != nil {
		t.Fatal(err)
	}

	if s.Rules["started"].On || !s.Rules["cancelled"].On || s.Rules["failed"].Priority != 1 || s.Rules["started"].Priority != 5 {
		t.Errorf("%+v", s.Rules)
	}

	if s.Rules["finished"].Tags != "tada,printer" || s.ConnectURL != "" {
		t.Errorf("%+v %q", s.Rules["finished"], s.ConnectURL)
	}

	if err = s.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAValueOfAnotherShapeIsStillRefused(t *testing.T) {
	for _, raw := range []string{
		`{"notify_started":[true]}`,
		`{"notify_started":{"on":true}}`,
		`{"priority_failed":1.5}`,
		`{"priority_failed":"1.5"}`,
		`{"priority_failed":9007199254740993}`,
	} {
		s, err := parseSettings(t, raw)
		if err == nil {
			err = s.validate()
		}

		if err == nil {
			t.Errorf("%s was accepted", raw)
		}
	}
}

func TestTheTimeZoneIsCheckedAndUsed(t *testing.T) {
	s, err := parseSettings(t, `{"timezone":"America/New_York"}`)
	if err == nil {
		err = s.validate()
	}

	if err != nil {
		t.Fatal(err)
	}

	if got := clock(base, s.location()); got != "05:00" {
		t.Errorf("10:00 UTC in New York is %q, want 05:00", got)
	}

	for _, zone := range []string{"Mars/Base", "new york", "../etc/passwd"} {
		s, err = parseSettings(t, `{"timezone":"`+zone+`"}`)
		if err == nil {
			err = s.validate()
		}

		if err == nil {
			t.Errorf("%q was accepted", zone)
		}
	}

	empty, _ := parseSettings(t, `{}`)
	if empty.location() != time.Local {
		t.Error("no time zone should mean the zone the module runs in")
	}
}

func TestAMessageWritesItsTimesInTheChosenZone(t *testing.T) {
	s, err := parseSettings(t, `{"ntfy_topic":"`+goodTopic+`","timezone":"Asia/Tokyo","body_finished":"Ended {ended}"}`)
	if err != nil {
		t.Fatal(err)
	}

	m, _, _ := compose(s, "Core One", event.TypeDeviceJobSettled, settled(t, event.JobSettled{
		DisplayName: "a", Outcome: event.JobFinished, Ended: base,
	}))

	if m.Body != "Ended 19:00" {
		t.Errorf("body %q, want 10:00 UTC written as 19:00 in Tokyo", m.Body)
	}
}

func TestTheConnectAddressMustUseAPortTheManifestAllows(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1", "https://connect.lan", "http://127.0.0.1:8080", "https://c.lan:8443", "http://c.lan:80"} {
		s, err := parseSettings(t, `{"connect_url":"`+ok+`"}`)
		if err == nil {
			err = s.validate()
		}

		if err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}

	for _, bad := range []string{"http://127.0.0.1:18080", "https://c.lan:22", "http://c.lan:443x"} {
		s, err := parseSettings(t, `{"connect_url":"`+bad+`"}`)
		if err == nil {
			err = s.validate()
		}

		if err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

// A printer is not limited to a handful of cameras: there is one setting, and
// it holds as many as there are printers.
func TestAnyNumberOfPrintersCanHaveACamera(t *testing.T) {
	pairs := map[string]string{}
	for i := range 40 {
		pairs[fmt.Sprintf("SER-%d", i)] = fmt.Sprintf("cam %d", i)
	}

	value, err := json.Marshal(pairs)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(map[string]string{"cameras": string(value)})
	if err != nil {
		t.Fatal(err)
	}

	s, err := parseSettings(t, string(raw))
	if err != nil {
		t.Fatal(err)
	}

	if len(s.Cameras) != 40 || s.Cameras["SER-39"] != "cam 39" {
		t.Fatalf("%d cameras", len(s.Cameras))
	}
}

func TestNoCamerasIsAnEmptyOrAbsentSetting(t *testing.T) {
	for _, raw := range []string{`{}`, `{"cameras":""}`, `{"cameras":"{}"}`, `{"cameras":null}`} {
		s, err := parseSettings(t, raw)
		if err != nil || len(s.Cameras) != 0 {
			t.Errorf("%s: %v %v", raw, err, s.Cameras)
		}
	}
}

func TestSpacesAroundACameraAreNotPartOfIt(t *testing.T) {
	s, err := parseSettings(t, `{"cameras":"{\" SER-A \":\"  bench-top \"}"}`)
	if err != nil {
		t.Fatal(err)
	}

	if s.Cameras["SER-A"] != "bench-top" || len(s.Cameras) != 1 {
		t.Fatalf("%q", s.Cameras)
	}
}
