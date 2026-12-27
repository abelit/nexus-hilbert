package collector

import (
	"errors"
	"testing"
)

func TestClassifyHostKind(t *testing.T) {
	cases := []struct {
		name        string
		files       map[string]string
		wantKind    string
		wantSource  string
		wantConfMin float64
	}{
		{
			name: "hypervisor marker wins",
			files: map[string]string{
				"/sys/hypervisor/type": "xen\n",
			},
			wantKind: HostKindVirtualMachine, wantSource: "edge:sysfs-hypervisor", wantConfMin: 0.9,
		},
		{
			name: "qemu dmi is virtual machine",
			files: map[string]string{
				"/sys/class/dmi/id/sys_vendor":   "QEMU",
				"/sys/class/dmi/id/product_name": "Standard PC (Q35 + ICH9, 2009)",
			},
			wantKind: HostKindVirtualMachine, wantSource: "edge:dmi", wantConfMin: 0.85,
		},
		{
			name: "cloud vendor is cloud instance",
			files: map[string]string{
				"/sys/class/dmi/id/sys_vendor":   "Amazon EC2",
				"/sys/class/dmi/id/product_name": "m7i.large",
			},
			wantKind: HostKindCloudInstance, wantSource: "edge:dmi", wantConfMin: 0.85,
		},
		{
			name: "bare metal dmi is physical server",
			files: map[string]string{
				"/sys/class/dmi/id/sys_vendor":   "Dell Inc.",
				"/sys/class/dmi/id/product_name": "PowerEdge R750",
			},
			wantKind: HostKindPhysicalServer, wantSource: "edge:dmi", wantConfMin: 0.8,
		},
		{
			name:        "no signals stays unknown",
			files:       map[string]string{},
			wantKind:    "", wantSource: "", wantConfMin: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			read := func(path string) (string, error) {
				v, ok := tc.files[path]
				if !ok {
					return "", errors.New("not found")
				}
				return v, nil
			}
			kind, source, conf := classifyHostKind(read)
			if kind != tc.wantKind || source != tc.wantSource {
				t.Fatalf("got (%q, %q), want (%q, %q)", kind, source, tc.wantKind, tc.wantSource)
			}
			if conf < tc.wantConfMin || conf > 1 {
				t.Fatalf("confidence = %v, want >= %v and <= 1", conf, tc.wantConfMin)
			}
		})
	}
}
