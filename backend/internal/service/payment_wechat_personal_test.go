package service

import "testing"

func TestWechatPersonalTailCentCandidatesUsesCentWindow(t *testing.T) {
	got := wechatPersonalTailCentWindow(1000)
	if len(got) != 20 {
		t.Fatalf("len = %d, want 20", len(got))
	}
	if got[0] != 990 {
		t.Fatalf("first candidate = %d, want 990", got[0])
	}
	if got[len(got)-1] != 1009 {
		t.Fatalf("last candidate = %d, want 1009", got[len(got)-1])
	}
	for i := 1; i < len(got); i++ {
		if got[i] != got[i-1]+1 {
			t.Fatalf("candidate[%d] = %d, previous = %d, want continuous cents", i, got[i], got[i-1])
		}
	}
}

func TestWechatPersonalTailCentCandidatesSkipsNonPositiveMinorUnits(t *testing.T) {
	got := wechatPersonalTailCentWindow(5)
	if len(got) != 14 {
		t.Fatalf("len = %d, want 14", len(got))
	}
	if got[0] != 1 {
		t.Fatalf("first candidate = %d, want 1", got[0])
	}
	if got[len(got)-1] != 14 {
		t.Fatalf("last candidate = %d, want 14", got[len(got)-1])
	}
}
