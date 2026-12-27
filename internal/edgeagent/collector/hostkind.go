package collector

import (
	"os"
	"strings"
)

// Host kind classification evidence collected by the edge agent. Values match
// the CMDB host_kind enum; an unreadable platform signal yields an empty kind
// rather than a guess.
const (
	HostKindPhysicalServer = "physical_server"
	HostKindVirtualMachine = "virtual_machine"
	HostKindCloudInstance  = "cloud_instance"
)

var hostKindCloudMarkers = []string{
	"amazon ec2",
	"google compute engine",
	"google compute",
	"alibaba cloud",
	"aliyun",
	"tencent cloud",
	"huawei cloud",
	"microsoft corporation virtual machine",
	"windows azure",
}

var hostKindVirtualMarkers = []string{
	"qemu",
	"kvm",
	"vmware",
	"virtualbox",
	"innotek",
	"xen",
	"virtual machine",
	"openstack",
	"bochs",
	"parallels",
}

// detectHostKindEvidence reads host classification signals from sysfs. On
// platforms where those files do not exist it returns an empty classification.
func detectHostKindEvidence() (kind, source string, confidence float64) {
	return classifyHostKind(func(path string) (string, error) {
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	})
}

// classifyHostKind is split out so tests can supply fixture files.
func classifyHostKind(readFile func(string) (string, error)) (kind, source string, confidence float64) {
	if hypervisor, err := readFile("/sys/hypervisor/type"); err == nil && strings.TrimSpace(hypervisor) != "" {
		return HostKindVirtualMachine, "edge:sysfs-hypervisor", 0.95
	}

	parts := make([]string, 0, 4)
	readAny := false
	for _, path := range []string{
		"/sys/class/dmi/id/sys_vendor",
		"/sys/class/dmi/id/product_name",
		"/sys/class/dmi/id/board_vendor",
		"/sys/class/dmi/id/board_name",
	} {
		value, err := readFile(path)
		if err != nil {
			continue
		}
		readAny = true
		if v := strings.TrimSpace(value); v != "" {
			parts = append(parts, v)
		}
	}
	if !readAny || len(parts) == 0 {
		return "", "", 0
	}
	signature := strings.ToLower(strings.Join(parts, " "))
	for _, marker := range hostKindCloudMarkers {
		if strings.Contains(signature, marker) {
			return HostKindCloudInstance, "edge:dmi", 0.9
		}
	}
	for _, marker := range hostKindVirtualMarkers {
		if strings.Contains(signature, marker) {
			return HostKindVirtualMachine, "edge:dmi", 0.9
		}
	}
	return HostKindPhysicalServer, "edge:dmi", 0.85
}
