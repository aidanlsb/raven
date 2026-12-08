package cli

import "testing"

func TestFormatTraitPreviewChange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		item TraitBulkPreviewItem
		want string
	}{
		{
			name: "replace",
			item: TraitBulkPreviewItem{TraitType: "priority", OldValue: "low", NewValue: "high"},
			want: "@priority: low → high",
		},
		{
			name: "add",
			item: TraitBulkPreviewItem{TraitType: "due", NewValue: "2026-12-10", Added: true},
			want: "@due: (new) → 2026-12-10",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := formatTraitPreviewChange(tt.item); got != tt.want {
				t.Fatalf("formatTraitPreviewChange() = %q, want %q", got, tt.want)
			}
		})
	}
}
