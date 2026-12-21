package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxNameChars  = 200    // company and role_title, and the search text for them
	maxNotesChars = 10_000 // notes on an application or an event
	maxPage       = 1_000_000
)

// textField is one piece of caller-supplied text and the limit that applies to it. A nil value
// means the field was not sent, which is fine.
type textField struct {
	name  string
	value *string
	max   int
}

// trimField removes leading and trailing whitespace from a name field that was sent. Names are
// identifiers: "Acme " and "Acme" are the same company, and the stray space would otherwise be
// stored, shown, and have to be typed to find it again. Notes are prose and are left as typed. It
// runs before the checks below, so they judge what will be stored.
func trimField(value *string) {
	if value != nil {
		*value = strings.TrimSpace(*value)
	}
}

// firstTextProblem returns a message for the caller about the first field that cannot be accepted,
// or "" if all are fine. Postgres cannot store a NUL character or bytes that are not valid UTF-8, so
// they would come back as a 500; text over its limit would be stored and then break the layout, or
// cost memory on a small machine. Limits count characters, not bytes, so accents and emoji are fair.
func firstTextProblem(fields ...textField) string {
	for _, f := range fields {
		if f.value == nil {
			continue
		}
		if strings.ContainsRune(*f.value, 0) || !utf8.ValidString(*f.value) {
			return f.name + " contains a character that is not allowed"
		}
		if utf8.RuneCountInString(*f.value) > f.max {
			return fmt.Sprintf("%s is too long, the limit is %d characters", f.name, f.max)
		}
	}
	return ""
}

// pathID reads the numeric ID called name from the URL. If it is not a number it answers 400 and
// reports false.
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return id, true
}
