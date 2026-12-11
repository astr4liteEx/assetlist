package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type cpeForm struct {
	Input string `json:"input"`
	OK    bool   `json:"ok"`
	Key   string `json:"key"`
}

// TestCPEFormTable runs the shared CPE form table through assetlist's product
// merge rule. The same table lives in chainkit and every CPE consumer.
func TestCPEFormTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "cpe", "forms.json"))
	if err != nil {
		t.Fatalf("read form table: %v", err)
	}
	var cases []cpeForm
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("decode form table: %v", err)
	}
	for _, tc := range cases {
		if tc.OK {
			if key := "cpe:/" + tc.Key; !sameCPEKey(tc.Input, key) {
				t.Errorf("sameCPEKey(%q, %q) = false, want one product", tc.Input, key)
			}
			continue
		}
		if sameCPEKey(tc.Input, tc.Input) {
			t.Errorf("sameCPEKey(%q, itself) = true, want no product key", tc.Input)
		}
	}
}

// Two products from one vendor stay two components; only an exact key merges.
func TestCPEKeyKeepsVendorProductsApart(t *testing.T) {
	if sameCPEKey("cpe:/a:apache:tomcat:8.5.62", "cpe:/a:apache:http_server:2.4.58") {
		t.Fatal("two Apache products share a key")
	}
	if !sameCPEKey("cpe:/a:apache:tomcat:8.5.62", "cpe:2.3:a:apache:tomcat:8.5.63:*:*:*:*:*:*:*") {
		t.Fatal("one product's two versions do not share a key")
	}
}
