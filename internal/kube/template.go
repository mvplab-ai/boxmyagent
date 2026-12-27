package kube

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"

	rt "boxmyagent/internal/runtime"
)

const (
	pods   = "pods"
	claims = "persistentvolumeclaims"
	key    = "boxmyagent.com/"
)

type object struct {
	Version string         `json:"apiVersion"`
	Kind    string         `json:"kind"`
	Meta    metadata       `json:"metadata"`
	Spec    map[string]any `json:"spec"`
	Status  *status        `json:"status,omitempty"`
}
type metadata struct {
	Namespace         string            `json:"namespace"`
	Name              string            `json:"name"`
	Labels            map[string]string `json:"labels"`
	Annotations       map[string]string `json:"annotations"`
	UID               string            `json:"uid,omitempty"`
	DeletionTimestamp string            `json:"deletionTimestamp,omitempty"`
}
type status struct {
	Phase       string   `json:"phase"`
	AccessModes []string `json:"accessModes,omitempty"`
	Containers  []struct {
		Name     string `json:"name"`
		Restarts int    `json:"restartCount"`
		State    struct {
			Running *struct{} `json:"running"`
		} `json:"state"`
	} `json:"containerStatuses,omitempty"`
}

func (b *binding) resource(kind string) string {
	return "/api/v1/namespaces/" + b.Namespace + "/" + kind
}
func (b *binding) path(kind string) string { return b.resource(kind) + "/" + b.Name }
func (b *binding) template(kind string, pr Project, s rt.Spec) object {
	labels := map[string]string{"app.kubernetes.io/name": "boxmyagent", key + "project": s.Project, key + "id": s.ID}
	annotations := map[string]string{key + "owner": b.ClaimOwner}
	ob := object{Version: "v1", Kind: "PersistentVolumeClaim", Meta: metadata{Name: b.Name, Namespace: b.Namespace, Labels: labels, Annotations: annotations}}
	type m = map[string]any
	if kind == claims {
		ob.Spec = m{"storageClassName": pr.StorageClass, "accessModes": []any{"ReadWriteOncePod"}, "volumeMode": "Filesystem", "resources": m{"requests": m{"storage": fmt.Sprintf("%dMi", s.DiskMB)}}}
		return ob
	}
	ob.Kind = "Pod"
	labels[key+"generation"] = strconv.Itoa(b.Generation)
	labels[key+"instance"] = b.Instance
	annotations[key+"owner"] = b.Owner
	quota := m{"cpu": strconv.Itoa(s.CPU), "memory": fmt.Sprintf("%dMi", s.MemoryMB), "ephemeral-storage": "256Mi"}
	ob.Spec = m{
		"runtimeClassName": pr.RuntimeClass, "restartPolicy": "Never", "serviceAccountName": "sandbox-workload",
		"automountServiceAccountToken": false, "enableServiceLinks": false,
		"securityContext": m{"runAsNonRoot": true, "runAsUser": 10001.0, "runAsGroup": 10001.0, "fsGroup": 10001.0, "seccompProfile": m{"type": "RuntimeDefault"}},
		"volumes": []any{
			m{"name": "workspace", "persistentVolumeClaim": m{"claimName": b.Name}},
			m{"name": "tmp", "emptyDir": m{"sizeLimit": "128Mi"}},
		},
		"containers": []any{m{
			"name": "guest", "image": s.Image, "imagePullPolicy": "IfNotPresent", "stdin": true,
			"command": []any{"/usr/local/bin/boxmyagent-guest"}, "args": []any{b.Owner, "false"},
			"env":             []any{m{"name": "BOXMYAGENT_POD_UID", "valueFrom": m{"fieldRef": m{"apiVersion": "v1", "fieldPath": "metadata.uid"}}}},
			"securityContext": m{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": m{"drop": []any{"ALL"}}},
			"resources":       m{"requests": quota, "limits": quota},
			"volumeMounts":    []any{m{"name": "workspace", "mountPath": "/workspace"}, m{"name": "tmp", "mountPath": "/tmp"}},
		}},
	}
	return ob
}
func (b *binding) validate(kind string, pr Project, s rt.Spec, got object) error {
	expected := b.template(kind, pr, s)
	uid := b.PodUID
	if kind == claims {
		uid = b.ClaimUID
	}
	if got.Version != "v1" || got.Kind != expected.Kind || got.Meta.Name != b.Name || got.Meta.Namespace != b.Namespace || got.Meta.UID == "" || uid != "" && got.Meta.UID != uid ||
		got.Meta.Annotations[key+"owner"] != expected.Meta.Annotations[key+"owner"] {
		return errOwnership
	}
	for k, v := range expected.Meta.Labels {
		if got.Meta.Labels[k] != v {
			return errOwnership
		}
	}
	// Kubernetes adds default fields and normalizes quantities. Compare the
	// complete admitted spec after accounting for only documented defaults.
	buf, _ := json.Marshal(got.Spec)
	var raw map[string]any
	if json.Unmarshal(buf, &raw) != nil || raw == nil {
		return errPayload
	}
	check := func(o map[string]any, field string, def any) {
		if reflect.DeepEqual(o[field], def) {
			delete(o, field)
		}
	}
	if kind == pods {
		// Binding and placement are assigned by the scheduler and RuntimeClass.
		for _, k := range []string{"nodeName", "tolerations", "priority", "preemptionPolicy", "overhead", "nodeSelector", "terminationGracePeriodSeconds"} {
			delete(raw, k)
		}
		check(raw, "schedulerName", "default-scheduler")
		check(raw, "dnsPolicy", "ClusterFirst")
		check(raw, "serviceAccount", "sandbox-workload")
		for _, k := range []string{"hostPID", "hostIPC", "hostNetwork", "shareProcessNamespace"} {
			check(raw, k, false)
		}
		containers, ok := raw["containers"].([]any)
		if !ok || len(containers) != 1 {
			return errPayload
		}
		c, ok := containers[0].(map[string]any)
		if !ok {
			return errPayload
		}
		check(c, "tty", false)
		check(c, "stdinOnce", false)
		check(c, "terminationMessagePath", "/dev/termination-log")
		check(c, "terminationMessagePolicy", "File")
	} else {
		vol, _ := raw["volumeName"].(string)
		if b.Volume != "" && b.Volume != vol {
			return errOwnership
		}
		delete(raw, "volumeName")
	}
	if !equivalent(expected.Spec, raw, "") {
		return errPayload
	}
	return nil
}
func equivalent(a, b any, field string) bool {
	switch desired := a.(type) {
	case map[string]any:
		got, ok := b.(map[string]any)
		if !ok || len(got) != len(desired) {
			return false
		}
		for name, v := range desired {
			if !equivalent(v, got[name], name) {
				return false
			}
		}
		return true
	case []any:
		got, ok := b.([]any)
		if !ok || len(got) != len(desired) {
			return false
		}
		for i, v := range desired {
			if !equivalent(v, got[i], field) {
				return false
			}
		}
		return true
	case string:
		if desired == b {
			return true
		}
		if field == "storage" || field == "memory" {
			var mb int
			if _, err := fmt.Sscanf(desired, "%dMi", &mb); err == nil {
				for _, unit := range []struct {
					name string
					size int
				}{{"Gi", 1024}, {"Ti", 1024 * 1024}} {
					if mb%unit.size == 0 && b == fmt.Sprintf("%d%s", mb/unit.size, unit.name) {
						return true
					}
				}
			}
		}
		return false
	default:
		return a == b
	}
}
func (got object) ready(kind string) bool {
	if got.Meta.DeletionTimestamp != "" || got.Status == nil {
		return false
	}
	if kind == claims {
		vol, _ := got.Spec["volumeName"].(string)
		return vol != "" && got.Status.Phase == "Bound" && len(got.Status.AccessModes) == 1 && got.Status.AccessModes[0] == "ReadWriteOncePod"
	}
	c := got.Status.Containers
	return got.Status.Phase == "Running" && len(c) == 1 && c[0].Name == "guest" && c[0].Restarts == 0 && c[0].State.Running != nil
}
