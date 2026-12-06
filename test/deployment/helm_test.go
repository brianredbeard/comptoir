package deployment

import (
	"bytes"
	"io"
	"os/exec"
	"testing"

	"gopkg.in/yaml.v3"
)

type chartManifest struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Template struct {
			Spec struct {
				Containers []struct {
					Name string `yaml:"name"`
					Env  []struct {
						Name      string `yaml:"name"`
						Value     string `yaml:"value"`
						ValueFrom struct {
							SecretKeyRef struct {
								Name string `yaml:"name"`
								Key  string `yaml:"key"`
							} `yaml:"secretKeyRef"`
						} `yaml:"valueFrom"`
					} `yaml:"env"`
					VolumeMounts []struct {
						Name      string `yaml:"name"`
						MountPath string `yaml:"mountPath"`
					} `yaml:"volumeMounts"`
				} `yaml:"containers"`
				Volumes []struct {
					Name                  string `yaml:"name"`
					PersistentVolumeClaim struct {
						ClaimName string `yaml:"claimName"`
					} `yaml:"persistentVolumeClaim"`
				} `yaml:"volumes"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

func renderChart(t *testing.T, args ...string) ([]chartManifest, error) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	command := exec.Command("helm", append([]string{"template", "audit", "../../deploy/helm/chatplatform"}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(output))
	var manifests []chartManifest
	for {
		var manifest chartManifest
		if err := decoder.Decode(&manifest); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode rendered chart: %v", err)
		}
		if manifest.Kind != "" {
			manifests = append(manifests, manifest)
		}
	}
	return manifests, nil
}

func TestChartWiresRuntimeConfigAndDurableUploads(t *testing.T) {
	manifests, err := renderChart(t)
	if err != nil {
		t.Fatal(err)
	}
	var api, sidecar *chartManifest
	var pvc *chartManifest
	for i := range manifests {
		m := &manifests[i]
		switch m.Metadata.Name {
		case "audit-api":
			api = m
		case "audit-sidecar":
			sidecar = m
		case "audit-uploads":
			pvc = m
		}
	}
	if api == nil || sidecar == nil || pvc == nil {
		t.Fatalf("expected API, sidecar and upload claim; got %d manifests", len(manifests))
	}
	apiEnv := map[string]string{}
	for _, env := range api.Spec.Template.Spec.Containers[0].Env {
		apiEnv[env.Name] = env.Value
	}
	for name, expected := range map[string]string{
		"CHATPLATFORM_MODE":             "scaled",
		"CHATPLATFORM_EXTERNAL_URL":     "https://chat.example.com",
		"CHATPLATFORM_SPICEDB_ENDPOINT": "spicedb:50051",
		"CHATPLATFORM_UPLOAD_DIR":       "/var/lib/chatplatform/uploads",
	} {
		if apiEnv[name] != expected {
			t.Errorf("API %s = %q; want %q", name, apiEnv[name], expected)
		}
	}
	for _, env := range api.Spec.Template.Spec.Containers[0].Env {
		if env.Name == "CHATPLATFORM_SPICEDB_TOKEN" && (env.ValueFrom.SecretKeyRef.Name != "chatplatform-spicedb-credentials" || env.ValueFrom.SecretKeyRef.Key != "token") {
			t.Errorf("SpiceDB token secret = %#v", env.ValueFrom.SecretKeyRef)
		}
	}
	sideEnv := map[string]bool{}
	for _, env := range sidecar.Spec.Template.Spec.Containers[0].Env {
		sideEnv[env.Name] = true
	}
	for _, name := range []string{"CHATPLATFORM_DB_HOST", "CHATPLATFORM_DB_PORT", "CHATPLATFORM_DB_NAME", "CHATPLATFORM_DB_USER", "CHATPLATFORM_DB_PASSWORD", "CHATPLATFORM_DB_SSLMODE"} {
		if !sideEnv[name] {
			t.Errorf("sidecar missing %s", name)
		}
	}
	for _, env := range sidecar.Spec.Template.Spec.Containers[0].Env {
		if env.Name == "CHATPLATFORM_DB_PASSWORD" && (env.ValueFrom.SecretKeyRef.Name != "chatplatform-db-credentials" || env.ValueFrom.SecretKeyRef.Key != "password") {
			t.Errorf("sidecar database secret = %#v", env.ValueFrom.SecretKeyRef)
		}
	}
	container := api.Spec.Template.Spec.Containers[0]
	if len(container.VolumeMounts) != 1 || container.VolumeMounts[0].MountPath != "/var/lib/chatplatform/uploads" {
		t.Errorf("API upload mount = %#v", container.VolumeMounts)
	}
	if len(api.Spec.Template.Spec.Volumes) != 1 || api.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim.ClaimName != "audit-uploads" {
		t.Errorf("API volumes = %#v", api.Spec.Template.Spec.Volumes)
	}
}

func TestChartRejectsMultipleAPIReplicasWithSingleWriterVolume(t *testing.T) {
	if _, err := renderChart(t, "--set", "api.replicas=2"); err == nil {
		t.Fatal("chart accepted multiple API replicas with a ReadWriteOnce upload volume")
	}
}

func TestChartAllowsMultipleAPIReplicasWithSharedVolume(t *testing.T) {
	if _, err := renderChart(t, "--set", "api.replicas=2", "--set", "uploads.accessModes[0]=ReadWriteMany"); err != nil {
		t.Fatalf("shared upload volume should permit multiple replicas: %v", err)
	}
}
