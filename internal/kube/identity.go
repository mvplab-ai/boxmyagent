package kube

import rt "boxmyagent/internal/runtime"

// Binding identifies the exact project profile without disclosing the API
// address, token, certificate material or any host path. Live API discovery
// remains the responsibility of CheckProject.
func (p *Provider) Binding(project, image string) (map[string]any, error) {
	if err := p.qualified(project, image); err != nil {
		return nil, err
	}
	pr := p.cfg.Projects[project]
	return map[string]any{
		"namespace": pr.Namespace, "cluster": p.cluster, "image": image,
		"runtime_class": pr.RuntimeClass, "storage_class": pr.StorageClass,
	}, nil
}

// Resources reports the last verified identities for the supplied live
// instance. These are comparison values, never a replacement for live reads
// or evidence that a writer has stopped.
func (p *Provider) Resources(s rt.Spec) (map[string]any, error) {
	var ids map[string]any
	err := p.journal(s, false, func(i *instance) error {
		if i.Generation != s.Generation || i.Instance != s.Instance || i.Phase != "ready" || i.PendingPod || i.PendingClaim || i.PodUID == "" || i.ClaimUID == "" || i.Volume == "" || i.Owner == "" {
			return errOwnership
		}
		ids = map[string]any{"pod_uid": i.PodUID, "claim_uid": i.ClaimUID}
		return nil
	})
	return ids, err
}
