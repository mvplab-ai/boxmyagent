package gpu

import (
	"strings"
	"testing"
)

func TestHardwareInventory(t *testing.T) {
	raw := two + ", NVIDIA H100 80GB HBM3, 580.1, Disabled\n" + one + ", Tesla T4, 580.1, [N/A]"
	cards, e := inventory(raw, "570.1\n580.1")
	if e != nil || len(cards) != 2 || cards[0].UUID != one {
		t.Fatal(cards, e)
	}
	for _, s := range []string{"", raw + "\n" + raw, strings.ReplaceAll(raw, "580.1", "580.11"), strings.ReplaceAll(raw, "Disabled", "Enabled"), strings.ReplaceAll(raw, "T4", "unsupported"), strings.ReplaceAll(raw, one, "MIG-"+one)} {
		if _, e = inventory(s, "580.1"); e == nil {
			t.Fatal("unsupported inventory accepted")
		}
	}
}
