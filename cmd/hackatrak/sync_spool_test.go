package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/spool"
	"github.com/hackastak/hackatrak/internal/store"
	"github.com/hackastak/hackatrak/internal/vault"
)

func TestSyncSpoolerWritesSpoolAndLeavesNote(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vaultPath := filepath.Join(home, "vault")
	root := filepath.Join(home, "Developer")
	repo := filepath.Join(root, "example-service")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := placeWeekFixture(t, vaultPath)
	before, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-b", "PROJ-9")
	gitCommitAt(t, repo, commitOnToday(-time.Minute), "me@example.com", "Me", "spool the work day")
	writeConfigBody(t, home, "vault_path = "+quote(vaultPath)+"\nrole = \"spooler\"\naccount = \"work\"\nticket_regex = 'PROJ-\\d+'\n\n[[roots]]\npath = "+quote(root)+"\nbucket = \"Work\"\n\n[git]\nauthor_emails = [\"me@example.com\"]\n")

	out, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if strings.Contains(out, "sync: wrote") {
		t.Fatalf("spooler reported a note write: %q", out)
	}
	after, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("spooler changed the weekly note")
	}

	now := time.Now()
	path, err := spool.Path(filepath.Join(vaultPath, config.DefaultSpoolDir), "work", now)
	if err != nil {
		t.Fatal(err)
	}
	file, err := spool.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.Account != "work" || len(file.Days) != 1 {
		t.Fatalf("spool = %#v", file)
	}
	day := file.Days[0]
	if day.Date != now.Format("2006-01-02") || day.Bucket != config.DefaultHandoffBucket || day.Slug != "example-service" {
		t.Fatalf("day = %#v", day)
	}
	if day.Ticket != "PROJ-9" || strings.Contains(day.Text, "<!-- ht:") {
		t.Fatalf("day text = %#v", day)
	}
	if !strings.Contains(day.Text, "- [[example-service]] (PROJ-9): spool the work day") {
		t.Fatalf("text = %q", day.Text)
	}

	again, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("second sync: %v\n%s", err, again)
	}
	reread, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reread, before) {
		t.Fatal("second spooler run changed the weekly note")
	}
}

func TestSyncSpoolerIdleDoesNotCreateSpoolOrNote(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vaultPath := filepath.Join(home, "vault")
	root := filepath.Join(home, "Developer")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(vaultPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfigBody(t, home, "vault_path = "+quote(vaultPath)+"\nrole = \"spooler\"\naccount = \"work\"\n\n[[roots]]\npath = "+quote(root)+"\nbucket = \"Work\"\n\n[git]\nauthor_emails = [\"me@example.com\"]\n")

	out, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	notePath, err := vault.NotePath(vaultPath, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(notePath); !os.IsNotExist(err) {
		t.Fatalf("idle spooler created the note: %v", err)
	}
	spoolPath, err := spool.Path(filepath.Join(vaultPath, config.DefaultSpoolDir), "work", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(spoolPath); !os.IsNotExist(err) {
		t.Fatalf("idle spooler created %s: %v", spoolPath, err)
	}
}

// TestSyncWriterMergesSpoolIntoWork spools a work day for each weekday of
// the current ISO week. Spool days splice under their own date, so every
// weekday is covered on every run, whatever today is. The fixture already
// has a marked work bullet under Monday, which the Monday case replaces.
func TestSyncWriterMergesSpoolIntoWork(t *testing.T) {
	monday := isoWeekMonday(time.Now())
	for offset := 0; offset < 5; offset++ {
		day := monday.AddDate(0, 0, offset)
		t.Run(day.Weekday().String(), func(t *testing.T) {
			testSyncWriterMergesSpoolDay(t, day)
		})
	}
}

// isoWeekMonday returns local midnight on the Monday of now's ISO week.
func isoWeekMonday(now time.Time) time.Time {
	back := (int(now.Weekday()) + 6) % 7
	y, m, d := now.AddDate(0, 0, -back).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

func testSyncWriterMergesSpoolDay(t *testing.T, spoolDay time.Time) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	vaultPath := filepath.Join(home, "vault")
	root := filepath.Join(home, "Developer")
	repo := filepath.Join(root, "demo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := placeWeekFixture(t, vaultPath)
	before, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-b", "main")
	gitCommitAt(t, repo, commitOnToday(-time.Minute), "me@example.com", "Me", "personal line")
	writeWriterConfig(t, home, vaultPath, root)

	now := time.Now()
	year, week := now.ISOWeek()
	spoolDir := filepath.Join(vaultPath, config.DefaultSpoolDir)
	spoolPath, err := spool.Path(spoolDir, "work", now)
	if err != nil {
		t.Fatal(err)
	}
	otherWeek, err := spool.Name("other", year, week%53+1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(spoolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spoolDir, otherWeek), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = spool.Write(spoolPath, spool.File{
		Version: spool.Version,
		Account: "work",
		Year:    year,
		Week:    week,
		Days: []spool.Day{
			{
				Date:   spoolDay.Format("2006-01-02"),
				Bucket: "Work",
				Slug:   "example-service",
				Ticket: "PROJ-9",
				Text:   "- [[example-service]] (PROJ-9): arrived from the spool",
			},
			{
				Date:   now.Format("2006-01-02"),
				Bucket: "Hackastak",
				Slug:   "not-work",
				Text:   "- [[not-work]]: must stay out of the note",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if !strings.Contains(out, "sync: wrote 2 bullets") {
		t.Fatalf("output = %q, want own bullet plus Work spool bullet", out)
	}
	note := readNote(t, notePath)
	weekday := now.Weekday().String()
	spoolWeekday := spoolDay.Weekday().String()
	workSide := weekdaySection(t, note, config.DefaultHandoffBucket, spoolWeekday)
	if !strings.Contains(workSide, "- [[example-service]] (PROJ-9): arrived from the spool <!-- ht:example-service -->") {
		t.Fatalf("Work %s = %q", spoolWeekday, workSide)
	}
	if strings.Contains(note, "ht:not-work") || strings.Contains(note, "must stay out") {
		t.Fatalf("non-Work spool day was spliced:\n%s", note)
	}
	own := weekdaySection(t, note, "Hackastak", weekday)
	if !strings.Contains(own, "- [[demo]]: personal line <!-- ht:demo -->") {
		t.Fatalf("Hackastak %s = %q", weekday, own)
	}
	if strings.Contains(workSide, "ht:demo") {
		t.Fatalf("own bullet landed in Work:\n%s", workSide)
	}

	again, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("second sync: %v\n%s", err, again)
	}
	if strings.Contains(again, "sync: wrote") {
		t.Fatalf("re-run wrote bullets: %q", again)
	}
	reread := readNote(t, notePath)
	rereadDay := weekdaySection(t, reread, config.DefaultHandoffBucket, spoolWeekday)
	if strings.Count(rereadDay, "<!-- ht:example-service -->") != 1 {
		t.Fatalf("re-run duplicated the Work marker under %s:\n%s", spoolWeekday, rereadDay)
	}
	if reread != note {
		t.Fatal("re-run changed the note")
	}
	if !strings.Contains(reread, "set up production repo infra") && !bytes.Contains(before, []byte("set up production repo infra")) {
		t.Fatal("fixture lost an unmarked line")
	}
}

func TestSpoolBulletsUseConfiguredHandoffBucket(t *testing.T) {
	spoolDir := t.TempDir()
	now := time.Now()
	year, week := now.ISOWeek()
	path, err := spool.Path(spoolDir, "work", now)
	if err != nil {
		t.Fatal(err)
	}
	date := now.Format("2006-01-02")
	if _, err := spool.Write(path, spool.File{
		Version: spool.Version,
		Account: "work",
		Year:    year,
		Week:    week,
		Days: []spool.Day{
			{Date: date, Bucket: " Day Job ", Slug: "kept", Text: "- [[kept]]: in the handoff heading"},
			{Date: date, Bucket: "Work", Slug: "dropped", Text: "- [[dropped]]: default heading, not configured"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{SpoolDir: spoolDir, HandoffBucket: "Day Job"}
	got, err := spoolBullets(cfg, now, nil)
	if err != nil {
		t.Fatalf("spoolBullets() error = %v", err)
	}
	if len(got) != 1 || got[0].Slug != "kept" || got[0].Bucket != "Day Job" {
		t.Fatalf("spoolBullets() = %#v, want only the Day Job day", got)
	}
}

func TestWriteSpoolKeepsEarlierDaysOfTheWeek(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Developer")
	repo := filepath.Join(root, "example-service")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-b", "main")
	repo = resolved(t, repo)
	db, err := store.Open(filepath.Join(t.TempDir(), "hackatrak.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// 2026-11-09 is the Monday of 2026-W46; the sync runs that Wednesday.
	monday := time.Date(2026, time.November, 9, 10, 0, 0, 0, time.Local)
	wednesday := monday.AddDate(0, 0, 2)
	for _, event := range []store.Event{
		{Kind: store.KindCommit, Hash: "aaa", RepoPath: repo, OccurredAt: monday, Branch: "main", Subject: "monday work"},
		{Kind: store.KindCommit, Hash: "bbb", RepoPath: repo, OccurredAt: wednesday, Branch: "main", Subject: "wednesday work"},
	} {
		if _, err := db.InsertEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	spoolDir := t.TempDir()
	cfg := config.Config{
		Role:     config.RoleSpooler,
		Account:  "work",
		SpoolDir: spoolDir,
		Roots:    []config.Root{{Path: root, Bucket: "Work"}},
	}

	if err := writeSpool(cfg, db, wednesday.Add(time.Hour), nil); err != nil {
		t.Fatalf("writeSpool() error = %v", err)
	}
	path, err := spool.Path(spoolDir, "work", wednesday)
	if err != nil {
		t.Fatal(err)
	}
	file, err := spool.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	var dates []string
	for _, day := range file.Days {
		dates = append(dates, day.Date)
	}
	if got := strings.Join(dates, ","); got != "2026-11-09,2026-11-11" {
		t.Fatalf("spool days = %s, want Monday and Wednesday", got)
	}
}
