package document

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

func Hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func Encode(x any) []byte {
	b, err := json.Marshal(x)
	if err != nil {
		panic(err)
	}
	return b
}

func Source(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.ContainsAny(p, "\\\x00\r\n") && !strings.HasPrefix(p, ".") && !strings.Contains(p, "/.")
}
