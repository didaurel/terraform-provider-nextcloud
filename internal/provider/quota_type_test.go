package provider

import (
	"context"
	"testing"
)

// Expected byte values for the first rows were observed on a real
// Nextcloud 35.0.3 (set via the API, read back from quota.quota).
func TestParseQuota(t *testing.T) {
	cases := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "5 GB", want: 5368709120},
		{in: "5GB", want: 5368709120},
		{in: "512 MB", want: 536870912},
		{in: "1073741824", want: 1073741824},
		{in: "1.5 GB", want: 1610612736},
		{in: "none", want: quotaUnlimited},
		{in: "NONE", want: quotaUnlimited},
		{in: "1 kb", want: 1024},
		{in: "1k", want: 1024},
		{in: "10 B", want: 10},
		{in: "2 TB", want: 2 << 40},
		{in: "default", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "", wantErr: true},
		{in: "5 XB", wantErr: true},
		{in: "-5 GB", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseQuota(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseQuota(%q) = %d, want an error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseQuota(%q) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("parseQuota(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestQuotaSemanticEquals(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"5 GB", "5368709120", true},
		{"5 GB", "5GB", true},
		{"none", "none", true},
		{"5 GB", "5 MB", false},
		// Observed: Nextcloud rounds what it stores.
		{"1500 MB", "1610612736", true},
		{"5000000000", "5046586573", true},
		{"1500 MB", "1.4 GB", false},
		{"none", "0", false},
		{"garbage", "garbage", false}, // unparsable is never equal
	}
	for _, tc := range cases {
		t.Run(tc.a+"=="+tc.b, func(t *testing.T) {
			got, diags := NewQuotaValue(tc.a).StringSemanticEquals(context.Background(), NewQuotaValue(tc.b))
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if got != tc.want {
				t.Errorf("semantic %q == %q: got %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestQuotaFromBytes(t *testing.T) {
	if got := quotaFromBytes(quotaUnlimited); got != "none" {
		t.Errorf("quotaFromBytes(-3) = %q, want none", got)
	}
	if got := quotaFromBytes(5368709120); got != "5368709120" {
		t.Errorf("quotaFromBytes(5368709120) = %q", got)
	}
}

// Expected values computed by Nextcloud 35's own humanFileSize /
// computerFileSize.
func TestStoredQuota(t *testing.T) {
	for in, want := range map[int64]int64{
		quotaUnlimited: quotaUnlimited,
		0:              0,
		1023:           1023,
		1500:           1024,
		1572864000:     1610612736, // 1500 MB -> 1.5 GB
		5000000000:     5046586573, // -> 4.7 GB
		5368709120:     5368709120,
	} {
		got := storedQuota(in)
		if got != want {
			t.Errorf("storedQuota(%d) = %d, want %d", in, got, want)
		}
		if again := storedQuota(got); again != got {
			t.Errorf("storedQuota(%d) = %d: not stable", got, again)
		}
	}
}
