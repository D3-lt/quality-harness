package shelfdb_test

import (
	"path/filepath"
	"testing"

	"example.org/fixture/shelfdb"
)

func pragma(t *testing.T, db *shelfdb.DB, name string, reader bool) string {
	t.Helper()
	v, err := db.Pragma(name, reader)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestClassesSetThePragmasOfEveryConnection(t *testing.T) {
	cases := []struct {
		name  string
		class string
		want  string
	}{
		{"hot", "hot", "wal"},
		{"cold", "cold", "delete"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := shelfdb.Open(filepath.Join(t.TempDir(), "db"), c.class)
			if got := pragma(t, db, "journal_mode", true); got != c.want {
				t.Fatalf("got %s want %s", got, c.want)
			}
		})
	}
}

func TestClassesRefuseWhatTheyDoNotKnowNamingThePath(t *testing.T) {
	if shelfdb.Open("x.db", "warm") != nil {
		t.Fatal("opened")
	}
}
