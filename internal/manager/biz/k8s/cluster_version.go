package k8s

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/k8s"
)

// deriveClusterVersion picks the Kubernetes version to persist on the cluster
// from the node snapshots already ingested by inventory upload.
//
// THE CONTROL PLANE WINS over the worker majority: during a rolling upgrade
// the API server is already on the new version while most workers still run
// the old one. When no control-plane node reports a version, the most common
// non-empty kubelet version is used, with the newer version breaking ties.
func deriveClusterVersion(nodes []*model.Node) string {
	controlPlane := make([]string, 0, len(nodes))
	all := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		version := strings.TrimSpace(node.KubeletVersion)
		if version == "" {
			continue
		}
		all = append(all, version)
		if hasControlPlaneRole(node.LabelsJSON) {
			controlPlane = append(controlPlane, version)
		}
	}
	if version := dominantVersion(controlPlane); version != "" {
		return version
	}
	return dominantVersion(all)
}

func hasControlPlaneRole(labelsJSON string) bool {
	raw := strings.TrimSpace(labelsJSON)
	if raw == "" || raw == "{}" {
		return false
	}
	var labels map[string]string
	if err := json.Unmarshal([]byte(raw), &labels); err != nil {
		return false
	}
	if _, ok := labels["node-role.kubernetes.io/control-plane"]; ok {
		return true
	}
	_, ok := labels["node-role.kubernetes.io/master"]
	return ok
}

func dominantVersion(versions []string) string {
	if len(versions) == 0 {
		return ""
	}
	counts := make(map[string]int, len(versions))
	for _, version := range versions {
		counts[version]++
	}
	ordered := make([]string, 0, len(counts))
	for version := range counts {
		ordered = append(ordered, version)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if counts[ordered[i]] != counts[ordered[j]] {
			return counts[ordered[i]] > counts[ordered[j]]
		}
		return compareKubeVersions(ordered[i], ordered[j]) > 0
	})
	return ordered[0]
}

// compareKubeVersions compares numeric version segments (v1.37.10 > v1.37.2)
// and falls back to lexical order for non-numeric suffixes.
func compareKubeVersions(left, right string) int {
	leftParts := strings.Split(strings.TrimPrefix(strings.TrimSpace(left), "v"), ".")
	rightParts := strings.Split(strings.TrimPrefix(strings.TrimSpace(right), "v"), ".")
	length := len(leftParts)
	if len(rightParts) > length {
		length = len(rightParts)
	}
	for i := 0; i < length; i++ {
		var l, r string
		if i < len(leftParts) {
			l = leftParts[i]
		}
		if i < len(rightParts) {
			r = rightParts[i]
		}
		ln, lerr := leadingNumber(l)
		rn, rerr := leadingNumber(r)
		if lerr == nil && rerr == nil {
			if ln != rn {
				if ln > rn {
					return 1
				}
				return -1
			}
			lsuffix, rsuffix := versionSuffix(l), versionSuffix(r)
			if lsuffix == rsuffix {
				continue
			}
			// A release (no suffix) sorts after its prerelease candidates.
			if lsuffix == "" {
				return 1
			}
			if rsuffix == "" {
				return -1
			}
			if cmp := strings.Compare(lsuffix, rsuffix); cmp != 0 {
				return cmp
			}
			continue
		}
		if cmp := strings.Compare(l, r); cmp != 0 {
			return cmp
		}
	}
	return strings.Compare(left, right)
}

func versionSuffix(segment string) string {
	if idx := strings.IndexAny(segment, "-+"); idx >= 0 {
		return segment[idx:]
	}
	return ""
}

func leadingNumber(segment string) (int, error) {
	digits := segment
	if idx := strings.IndexAny(segment, "-+"); idx >= 0 {
		digits = segment[:idx]
	}
	if digits == "" {
		return 0, strconv.ErrSyntax
	}
	return strconv.Atoi(digits)
}
