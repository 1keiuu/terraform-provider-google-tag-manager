package discovery

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"strings"
	"testing"
)

// SHA256SUMS records the documents that scripts/update-discovery.sh fetched.
// A mismatch means a document was edited by hand or the checksums were not
// regenerated.
func TestEmbeddedDocumentsMatchChecksums(t *testing.T) {
	t.Parallel()
	file, err := os.Open("SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := make(map[string]bool)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			t.Fatalf("malformed SHA256SUMS line %q", scanner.Text())
		}
		name := path.Base(fields[1])
		content, err := documents.ReadFile(name)
		if err != nil {
			t.Fatalf("SHA256SUMS lists %s, which is not embedded: %v", fields[1], err)
		}
		sum := sha256.Sum256(content)
		if got := hex.EncodeToString(sum[:]); got != fields[0] {
			t.Errorf("%s: checksum %s does not match SHA256SUMS %s; run make update-discovery", name, got, fields[0])
		}
		checked[name] = true
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"v1.json", "v2.json"} {
		if !checked[name] {
			t.Errorf("SHA256SUMS does not list %s", name)
		}
	}
}
