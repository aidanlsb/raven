package commandimpl

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aidanlsb/raven/internal/querysvc"
)

func TestProjectionSpecs(t *testing.T) {
	t.Parallel()

	due := map[string]any{"query": "trait:due at($t)", "select": "value"}
	tests := []struct {
		name    string
		raw     any
		want    []querysvc.ProjectionSpec
		wantErr string
	}{
		{name: "absent", raw: nil, want: nil},
		{name: "empty string", raw: "  ", want: nil},
		{
			name: "object sorted by name",
			raw:  map[string]any{"priority": map[string]any{"query": "trait:priority at($t)", "select": "value"}, "due": due},
			want: []querysvc.ProjectionSpec{
				{Name: "due", Query: "trait:due at($t)", Select: "value"},
				{Name: "priority", Query: "trait:priority at($t)", Select: "value"},
			},
		},
		{
			name: "JSON string",
			raw:  `{"due": {"query": "trait:due at($t)", "select": "value"}}`,
			want: []querysvc.ProjectionSpec{{Name: "due", Query: "trait:due at($t)", Select: "value"}},
		},
		{name: "invalid JSON", raw: `{"due":`, wantErr: "invalid project JSON"},
		{name: "not an object", raw: []any{"x"}, wantErr: "project must be an object"},
		{name: "entry not an object", raw: map[string]any{"due": "trait:due"}, wantErr: "projection 'due' must be an object"},
		{name: "non-string value", raw: map[string]any{"due": map[string]any{"query": 3}}, wantErr: "projection 'due': query must be a string"},
		{name: "unknown key", raw: map[string]any{"due": map[string]any{"query": "trait:due at($t)", "field": "value"}}, wantErr: "unknown key 'field'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := projectionSpecs(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}
