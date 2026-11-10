package edb

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDockerFilesKeepTheRowsOfAFolderThatWasNotRead(t *testing.T) {
	at := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	row := func(path, kind string) DockerFileRow {
		return DockerFileRow{Path: path, Kind: kind, JSON: json.RawMessage(`{"path":"` + path + `"}`), ReadAt: at}
	}
	under := func(folders ...string) func(string) bool {
		return func(p string) bool { return underAny(p, folders) }
	}
	stored := []DockerFileRow{
		row("/a", DockerFileKindFolder),
		row("/a/Dockerfile", "dockerfile"),
		row("/a/old/Dockerfile", "dockerfile"),
		row("/b", DockerFileKindFolder),
		row("/b/compose.yaml", "compose"),
	}
	tests := []struct {
		name   string
		rows   []DockerFileRow
		read   func(string) bool
		chosen []string
		want   []string
	}{
		{
			"a read folder replaces its rows",
			[]DockerFileRow{row("/a", DockerFileKindFolder), row("/a/Dockerfile", "dockerfile")},
			under("/a"), []string{"/a", "/b"},
			[]string{"/a", "/a/Dockerfile", "/b", "/b/compose.yaml"},
		},
		{
			"a folder that was not read keeps its rows",
			nil, under(), []string{"/a", "/b"},
			[]string{"/a", "/a/Dockerfile", "/a/old/Dockerfile", "/b", "/b/compose.yaml"},
		},
		{
			"a row under no chosen folder goes",
			nil, under(), []string{"/a"},
			[]string{"/a", "/a/Dockerfile", "/a/old/Dockerfile"},
		},
		{
			"a scan given other folders keeps the owner's rows",
			[]DockerFileRow{row("/x", DockerFileKindFolder), row("/x/Dockerfile", "dockerfile")},
			under("/x"), []string{"/a", "/b"},
			[]string{"/a", "/a/Dockerfile", "/a/old/Dockerfile", "/b", "/b/compose.yaml"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := openTemp(t)
			if err := d.SaveDockerFiles(stored, under(), []string{"/a", "/b"}); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveDockerFiles(tc.rows, tc.read, tc.chosen); err != nil {
				t.Fatal(err)
			}
			got, err := d.DockerFiles()
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			for _, r := range got {
				paths = append(paths, r.Path)
			}
			if !slices.Equal(paths, tc.want) {
				t.Errorf("rows = %v, want %v", paths, tc.want)
			}
			for _, r := range got {
				if !strings.Contains(string(r.JSON), r.Path) || !r.ReadAt.Equal(at) {
					t.Errorf("row %s = %s at %v, want its stored body and time", r.Path, r.JSON, r.ReadAt)
				}
			}
		})
	}

	t.Run("an older database gets the table with no new version", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "engine.db")
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`PRAGMA user_version = 6`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		d, err := Open(path)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer d.Close()
		if err := d.SaveDockerFiles([]DockerFileRow{row("/a", DockerFileKindFolder)}, under("/a"), []string{"/a"}); err != nil {
			t.Fatalf("SaveDockerFiles: %v", err)
		}
		if got, err := d.DockerFiles(); err != nil || len(got) != 1 {
			t.Fatalf("DockerFiles = %v, %v; want the folder row", got, err)
		}
		if v := pragmaInt(t, d, "user_version"); v != 6 {
			t.Errorf("user_version = %d, want 6: an older engine must still open the database", v)
		}
	})
}
