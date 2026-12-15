package coding

import (
	"fmt"
	"strings"
	"testing"
)

func TestDescribeEdit(t *testing.T) {
	var before []string
	for i := 1; i <= 20; i++ {
		before = append(before, fmt.Sprintf("line %d", i))
	}
	after := append([]string{}, before...)
	after[4] = "line five"                                                // changed near the top
	after = append(after[:15], append([]string{"new"}, after[15:]...)...) // added further down
	c := describe("a.txt", "edit", strings.Join(before, "\r\n")+"\r\n", strings.Join(after, "\n")+"\n")
	if c.Added != 2 || c.Removed != 1 || c.Clipped {
		t.Fatalf("%+v", c)
	}
	// Changes more than six lines apart get their own hunks, each with three
	// lines of context. Windows line endings do not count as changes.
	want := "@@ -2,7 +2,7 @@\n line 2\n line 3\n line 4\n-line 5\n+line five\n line 6\n line 7\n line 8\n" +
		"@@ -13,6 +13,7 @@\n line 13\n line 14\n line 15\n+new\n line 16\n line 17\n line 18\n"
	if c.Diff != want {
		t.Fatalf("got\n%s\nwant\n%s", c.Diff, want)
	}
}

func TestDescribeMergesCloseChanges(t *testing.T) {
	c := describe("a", "edit", "a\nb\nc\nd\ne\nf\n", "A\nb\nc\nd\ne\nF\n")
	if strings.Count(c.Diff, "@@ -") != 1 || c.Added != 2 || c.Removed != 2 {
		t.Fatal(c.Diff)
	}
	if !strings.HasPrefix(c.Diff, "@@ -1,6 +1,6 @@\n-a\n+A\n b\n") {
		t.Fatal(c.Diff)
	}
}

func TestDescribeClipsLongChanges(t *testing.T) {
	long := strings.Repeat("x", diffMaxWidth+50)
	text := strings.Repeat(long+"\n", diffMaxLines+100)
	c := describe("big", "create", "", text)
	if !c.Clipped || c.Added != diffMaxLines+100 {
		t.Fatalf("clipped=%v added=%d", c.Clipped, c.Added)
	}
	lines := strings.Split(strings.TrimSuffix(c.Diff, "\n"), "\n")
	if len(lines) != diffMaxLines+1 || len(lines[1]) > diffMaxWidth+len("+…") {
		t.Fatalf("%d lines, first %d bytes", len(lines), len(lines[1]))
	}
	gone := describe("big", "delete", text, "")
	if gone.Removed != diffMaxLines+100 || gone.Added != 0 {
		t.Fatalf("%+v", gone.Removed)
	}
}

func TestDescribeReplacesHugeRegionsOutright(t *testing.T) {
	var a, b []string
	for i := range 1500 {
		a = append(a, fmt.Sprint("a", i))
		b = append(b, fmt.Sprint("b", i))
	}
	c := describe("x", "edit", strings.Join(a, "\n"), strings.Join(b, "\n"))
	if c.Added != 1500 || c.Removed != 1500 {
		t.Fatalf("%+v", c)
	}
}
