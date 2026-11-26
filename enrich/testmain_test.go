package enrich

import (
	"os"
	"testing"

	"github.com/xspeen/m-gear/db"
)

func TestMain(m *testing.M) {
	db.SuffixTestDatabase("enrich")
	os.Exit(m.Run())
}
