package query

import (
	"fmt"

	"github.com/aidanlsb/raven/internal/codes"
)

// Warning is a non-fatal query diagnostic. Validation and execution both
// produce warnings; callers surface them in the response envelope.
type Warning struct {
	Code    codes.WarningCode
	Message string
	// Ref is the unresolved target or binding name the warning is about.
	Ref string
}

// warningCollector accumulates warnings once per (code, ref, message). Query
// SQL can be built more than once per run (page plus count), so duplicates
// are expected and dropped.
type warningCollector struct {
	seen  map[string]struct{}
	items []Warning
}

func (c *warningCollector) add(w Warning) {
	if c == nil {
		return
	}
	key := string(w.Code) + "\x00" + w.Ref + "\x00" + w.Message
	if c.seen == nil {
		c.seen = make(map[string]struct{})
	}
	if _, ok := c.seen[key]; ok {
		return
	}
	c.seen[key] = struct{}{}
	c.items = append(c.items, w)
}

func (c *warningCollector) list() []Warning {
	if c == nil || len(c.items) == 0 {
		return nil
	}
	out := make([]Warning, len(c.items))
	copy(out, c.items)
	return out
}

// unresolvedTargetWarning describes a literal predicate target that does not
// resolve to an indexed object or section. matchesRaw is true when the
// predicate still matches stored raw reference text (refs()).
func unresolvedTargetWarning(predName, target string, matchesRaw bool) Warning {
	effect := "it matches nothing"
	if matchesRaw {
		effect = "matching by raw reference text only"
	}
	return Warning{
		Code:    codes.WarnQueryTargetUnresolved,
		Message: fmt.Sprintf("%s() target '%s' does not resolve to an object or section; %s", predName, target, effect),
		Ref:     target,
	}
}

func unusedBindingWarning(name string) Warning {
	return Warning{
		Code:    codes.WarnQueryBindingUnused,
		Message: fmt.Sprintf("$%s is bound but never used", name),
		Ref:     "$" + name,
	}
}
