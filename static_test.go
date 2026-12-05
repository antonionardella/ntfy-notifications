package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"gopkg.in/yaml.v3"
)

// hostLike is a string that names a host: an address with a scheme, or a name
// under a top-level domain people publish services on.
var hostLike = regexp.MustCompile(`(?i)://[a-z0-9]|\b[a-z0-9-]+\.(sh|com|org|net|io|dev|app|cloud|eu|cz)\b`)

// A file that connects out names no host. Where it connects is declared under
// egress in module.yaml, and Prusa's review reads the source for a host the
// manifest does not declare. The one place an address of ntfy's is written down
// is settings.go, which connects nowhere: the default server of a setting.
func TestAFileThatConnectsOutNamesNoHost(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	connecting := 0

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		source, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatal(readErr)
		}

		if !strings.Contains(string(source), "NewRequestWithContext") && !strings.Contains(string(source), "http.Client{") {
			continue
		}

		connecting++

		parsed, parseErr := parser.ParseFile(token.NewFileSet(), file, source, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}

		imports := map[*ast.BasicLit]bool{}

		for _, spec := range parsed.Imports {
			imports[spec.Path] = true
		}

		ast.Inspect(parsed, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING && !imports[lit] && hostLike.MatchString(lit.Value) {
				t.Errorf("%s names a host in %s, in a file that connects out", file, lit.Value)
			}

			return true
		})
	}

	if connecting < 2 {
		t.Errorf("the check found %d files that connect out, and the module has two: the sender and the pictures", connecting)
	}
}

// What egress says is sent is what is sent. Every tag a message can be filled in
// from needs a word in the declaration, so a tag added to the templates cannot
// leave the manifest saying less than the module does.
func TestTheEgressSaysEverythingAMessageCanCarry(t *testing.T) {
	document, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	declared, err := manifest.Parse("module.yaml", document, yaml.Unmarshal)
	if err != nil {
		t.Fatal(err)
	}

	var sends string

	for _, egress := range declared.Egress {
		if egress.Option == "ntfy_url" {
			sends = strings.ToLower(egress.Sends)
		}
	}

	if sends == "" {
		t.Fatal("no egress for ntfy_url says what it sends")
	}

	// The words a person reads for each tag. A tag with no entry is a tag whose
	// disclosure nobody wrote.
	words := map[string][]string{
		"printer":      {"printer name"},
		"file":         {"file name"},
		"outcome":      {"outcome"},
		"progress":     {"progress"},
		"time_printed": {"time printed"},
		"filament":     {"filament used"},
		"started":      {"start and end times"},
		"ended":        {"start and end times"},
		"dialog_title": {"dialog", "title and text"},
		"dialog_text":  {"dialog", "title and text"},
	}

	for tag := range tagNames {
		need, ok := words[tag]
		if !ok {
			t.Errorf("the tag {%s} has no words in this test: say in the egress what it sends, then add them here", tag)

			continue
		}

		for _, word := range need {
			if !strings.Contains(sends, word) {
				t.Errorf("a message can carry {%s}, and the egress does not say %q: %s", tag, word, sends)
			}
		}
	}

	// The manifest allows 300 characters, so the sources of a picture are said in
	// the entry for the Connect address, which is where the picture is fetched.
	for _, word := range []string{"topic", "priority", "tags", "picture", "access token"} {
		if !strings.Contains(sends, word) {
			t.Errorf("the egress does not say that it sends %q: %s", word, sends)
		}
	}

	if strings.Contains(sends, "nothing else") {
		t.Errorf("the egress claims nothing else is sent, and a message carries more than it lists is allowed to say: %s", sends)
	}
}

// The Connect address is asked for a picture of a printer's print file or of a
// camera, with the token, and the egress says so.
func TestTheEgressForConnectSaysWhatThePictureRequestsCarry(t *testing.T) {
	document, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	declared, err := manifest.Parse("module.yaml", document, yaml.Unmarshal)
	if err != nil {
		t.Fatal(err)
	}

	for _, egress := range declared.Egress {
		if egress.Option != "connect_url" {
			continue
		}

		sends := strings.ToLower(egress.Sends)
		for _, word := range []string{"token", "printer", "print file", "camera"} {
			if !strings.Contains(sends, word) {
				t.Errorf("a picture request carries the %q, and the egress does not say so: %s", word, egress.Sends)
			}
		}

		if strings.Contains(sends, "only") || strings.Contains(sends, "nothing else") {
			t.Errorf("the egress claims less is sent than is: %s", egress.Sends)
		}

		return
	}

	t.Error("no egress for connect_url")
}

// A page with no icon gets a puzzle piece in the sidebar, which says nothing of
// what the extension is. The manifest only accepts icons from a fixed list, and
// parsing it holds this one to that list.
func TestThePageHasAnIconOfItsOwn(t *testing.T) {
	document, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatal(err)
	}

	declared, err := manifest.Parse("module.yaml", document, yaml.Unmarshal)
	if err != nil {
		t.Fatal(err)
	}

	if declared.UI == nil || len(declared.UI.Contributes.Pages) == 0 {
		t.Fatal("the manifest declares no page")
	}

	for _, page := range declared.UI.Contributes.Pages {
		if page.Icon == "" || page.Icon == "puzzle" {
			t.Errorf("the page %q has the icon %q, which is the default puzzle piece", page.Path, page.Icon)
		}
	}
}
