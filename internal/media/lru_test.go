// SPDX-License-Identifier: GPL-3.0-or-later
package media

import "testing"

func TestVideoDecoder_TrueLRU96(t *testing.T) {
	vd := NewDemoVideoDecoder()
	defer vd.Close()

	// Populate 96 frames [0..95]
	for i := int64(0); i < 96; i++ {
		if _, err := vd.DecodeFrame(i); err != nil {
			t.Fatalf("DecodeFrame(%d) failed: %v", i, err)
		}
	}
	if got := vd.CacheLen(); got != 96 {
		t.Fatalf("expected 96 cached frames, got %d", got)
	}
	// Access frame 0 so it gets promoted to MRU; frame 1 is now the LRU victim
	f0, _ := vd.DecodeFrame(0)
	// Decode frame 96 -> should evict frame 1, keeping frame 0
	_, _ = vd.DecodeFrame(96)
	if got := vd.CacheLen(); got != 96 {
		t.Fatalf("expected cache bounded at 96, got %d", got)
	}
	f0Again, _ := vd.DecodeFrame(0)
	if f0Again != f0 {
		t.Fatalf("expected frame 0 to remain cached via true LRU promotion")
	}
}
