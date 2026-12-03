package setting

import (
	"errors"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// TestValidateUpgradeReleaseSettings covers the release feed stored by the
// Settings → Upgrade page. Metadata URLs need a path; the download base may be
// a bare origin. Both reject credentials, queries, and fragments so they cannot
// leak through logs or generated commands.
func TestValidateUpgradeReleaseSettings(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		key     string
		value   string
		wantErr bool
	}{
		{"empty clears row", model.KeyReleaseAPISources, "", false},
		{"single https metadata", model.KeyReleaseAPISources, "https://mirror.example.com/latest.json", false},
		{"ordered list", model.KeyReleaseAPISources, "https://a.example.com/latest.json\nhttps://b.example.com/latest.json", false},
		{"comma list", model.KeyReleaseAPISources, "https://a.example.com/latest.json,https://b.example.com/latest.json", false},
		{"duplicates collapse", model.KeyReleaseAPISources, "https://a.example.com/latest.json\nhttps://a.example.com/latest.json", false},
		{"origin without path", model.KeyReleaseAPISources, "https://mirror.example.com", true},
		{"missing scheme", model.KeyReleaseAPISources, "mirror.example.com/latest.json", true},
		{"unsupported scheme", model.KeyReleaseAPISources, "ftp://mirror.example.com/latest.json", true},
		{"credentials", model.KeyReleaseAPISources, "https://user:pass@mirror.example.com/latest.json", true},
		{"query", model.KeyReleaseAPISources, "https://mirror.example.com/latest.json?token=x", true},
		{"fragment", model.KeyReleaseAPISources, "https://mirror.example.com/latest.json#x", true},
		{"too many sources", model.KeyReleaseAPISources, "https://a.example.com/1\nhttps://a.example.com/2\nhttps://a.example.com/3\nhttps://a.example.com/4\nhttps://a.example.com/5\nhttps://a.example.com/6\nhttps://a.example.com/7\nhttps://a.example.com/8\nhttps://a.example.com/9", true},
		{"too long", model.KeyReleaseAPISources, "https://" + strings.Repeat("a", 600) + ".example.com/latest.json", true},
		{"empty download base", model.KeyReleaseDownloadBase, "", false},
		{"download base origin", model.KeyReleaseDownloadBase, "https://mirror.example.com", false},
		{"download base path", model.KeyReleaseDownloadBase, "https://mirror.example.com/releases/download", false},
		{"download base missing scheme", model.KeyReleaseDownloadBase, "mirror.example.com/releases", true},
		{"download base query", model.KeyReleaseDownloadBase, "https://mirror.example.com/releases?x=1", true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateSetting(model.CategoryUpgrade, tc.key, tc.value)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("validateSetting(%q=%q) = nil, want error", tc.key, tc.value)
				}
				if !errors.Is(err, errs.ErrInvalid) {
					t.Fatalf("error = %v, want errs.ErrInvalid", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateSetting(%q=%q) = %v, want nil", tc.key, tc.value, err)
			}
		})
	}
}

func TestValidateUpgradeReleaseSettings_RejectsUnknownKey(t *testing.T) {
	t.Parallel()
	if err := validateSetting(model.CategoryUpgrade, "unknown_key", "https://mirror.example.com/latest.json"); err == nil {
		t.Fatal("unknown upgrade setting should be rejected")
	}
}
