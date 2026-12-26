package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ryanlitalien/aida/internal/brain"
)

func TestTasksListSortAndDates(t *testing.T) {
	b, err := brain.Open(t.TempDir(), "test", "VOYAGE_API_KEY_UNSET_FOR_TESTS", "")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, r := range []brain.TaskRecord{
		{Slug: "a", Title: "Old urgent", Tags: []string{"p1"}, Created: "2026-01-05T12:00:00Z", TaskID: 1},
		{Slug: "b", Title: "Newest", Tags: []string{"p3"}, Created: "2026-03-05T12:00:00Z", TaskID: 2},
		{Slug: "c", Title: "Just edited", Tags: []string{"p2"}, Created: "2026-02-05T12:00:00Z", UpdatedAt: "2026-04-05T12:00:00Z", TaskID: 3},
	} {
		r.Status = "open"
		if err := b.DB.UpsertTask(&r); err != nil {
			t.Fatal(err)
		}
	}
	for sort, first := range map[string]string{"": "Old urgent", "newest": "Newest", "updated": "Just edited"} {
		in, _ := json.Marshal(map[string]string{"sort": sort})
		out, err := tasksListTool(b).Run(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if line := strings.SplitN(out, "\n", 2)[0]; !strings.Contains(line, first) {
			t.Errorf("sort %q: first line %q, want %q", sort, line, first)
		}
		if !strings.Contains(out, "created 2026-02-05, updated 2026-04-05") {
			t.Errorf("dates missing:\n%s", out)
		}
	}
}
