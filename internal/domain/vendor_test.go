package domain

import "testing"

func TestCheckTaxIDs(t *testing.T) {
	tests := []struct {
		gstin, pan   string
		wantG, wantP string
		wantErr      bool
	}{
		{gstin: "", pan: "", wantG: "", wantP: ""},
		{gstin: " 06aabcj1234k1z5 ", pan: "", wantG: "06AABCJ1234K1Z5", wantP: "AABCJ1234K"}, // PAN taken from the GSTIN
		{gstin: "06AABCJ1234K1Z5", pan: "aabcj1234k", wantG: "06AABCJ1234K1Z5", wantP: "AABCJ1234K"},
		{gstin: "", pan: "ABCDE1234F", wantP: "ABCDE1234F"},
		{gstin: "06AABCJ1234K1Z5", pan: "ABCDE1234F", wantErr: true}, // PAN does not match the GSTIN
		{gstin: "06AABCJ1234K1Y5", wantErr: true},                    // 14th character must be Z
		{gstin: "6AABCJ1234K1Z5", wantErr: true},
		{pan: "ABCD1234F", wantErr: true},
	}
	for _, tt := range tests {
		g, p, err := CheckTaxIDs(tt.gstin, tt.pan)
		if (err != nil) != tt.wantErr {
			t.Errorf("CheckTaxIDs(%q, %q) err = %v, wantErr %v", tt.gstin, tt.pan, err, tt.wantErr)
			continue
		}
		if err == nil && (g != tt.wantG || p != tt.wantP) {
			t.Errorf("CheckTaxIDs(%q, %q) = %q, %q; want %q, %q", tt.gstin, tt.pan, g, p, tt.wantG, tt.wantP)
		}
	}
}
