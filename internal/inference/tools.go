package inference

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type object = map[string]any
type definition struct {
	description string
	fields      []string
}

var definitions = map[string]definition{
	"sandbox_run":        {"Run an argument vector directly in the offline sandbox workspace.", []string{"argv"}},
	"sandbox_read_file":  {"Read a workspace-relative text file.", []string{"path"}},
	"sandbox_write_file": {"Write text to a workspace-relative file.", []string{"path", "content"}},
	"sandbox_list_files": {"List a workspace directory. Use . for the root.", []string{"path"}},
}

func (d definition) schema() object {
	properties := object{}
	for _, field := range d.fields {
		v := object{"type": "string"}
		if field == "argv" {
			v = object{"type": "array", "items": object{"type": "string"}}
		}
		properties[field] = v
	}
	return object{"type": "object", "properties": properties, "required": d.fields, "additionalProperties": false}
}
func ValidateTools(names []string) error {
	if len(names) > len(definitions) {
		return ErrInvalidRequest
	}
	for i, n := range names {
		if _, ok := definitions[n]; !ok || slices.Contains(names[:i], n) {
			return ErrInvalidRequest
		}
	}
	return nil
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ValidateCall checks the exact, case-sensitive argument shape. Authorization
// and race-safe path resolution still happen in the controller and workspace.
func ValidateCall(c Call, tools []string) error {
	def, ok := definitions[c.Name]
	if !ok || !slices.Contains(tools, c.Name) || !idPattern.MatchString(c.ID) || len(c.Arguments) > 128<<10 || !uniqueJSON(c.Arguments) {
		return ErrInvalidRequest
	}
	var values object
	if json.Unmarshal(c.Arguments, &values) != nil || len(values) != len(def.fields) {
		return ErrInvalidRequest
	}
	for _, field := range def.fields {
		switch field {
		case "argv":
			argv, ok := values[field].([]any)
			if !ok || len(argv) == 0 || len(argv) > 256 {
				return ErrInvalidRequest
			}
			for i, item := range argv {
				a, ok := item.(string)
				if !ok || i == 0 && a == "" || len(a) > 32<<10 || strings.ContainsRune(a, 0) {
					return ErrInvalidRequest
				}
			}
		case "path":
			p, ok := values[field].(string)
			if !ok || !fs.ValidPath(p) || p == "." && c.Name != "sandbox_list_files" || len(p) > 4096 || strings.Contains(p, "\\") || strings.IndexFunc(p, unicode.IsControl) >= 0 {
				return ErrInvalidRequest
			}
		case "content":
			v, ok := values[field].(string)
			if !ok || len(v) > 64<<10 || strings.ContainsRune(v, 0) {
				return ErrInvalidRequest
			}
		}
	}
	return nil
}

// encoding/json otherwise accepts duplicate keys. Reject ambiguity before
// converting a model decision into a durable tool operation.
func uniqueJSON(b []byte) bool {
	if !utf8.Valid(b) || !json.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var walk func(int) bool
	walk = func(depth int) bool {
		if depth > 32 {
			return false
		}
		v, e := d.Token()
		if e != nil {
			return false
		}
		switch v {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				name, ok := k.(string)
				// Go's JSON struct decoding folds case even for tagged fields.
				// Do not allow a second spelling to replace a parsed value.
				name = strings.ToLower(name)
				if e != nil || !ok || seen[name] || !walk(depth+1) {
					return false
				}
				seen[name] = true
			}
		case json.Delim('['):
			for d.More() {
				if !walk(depth + 1) {
					return false
				}
			}
		default:
			return true
		}
		_, e = d.Token()
		return e == nil
	}
	if !walk(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
