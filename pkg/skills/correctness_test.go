package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wechat-robot-client/pkg/robotctx"
)

type correctnessSkillRepo struct {
	records map[string]SkillRecord
}

func (r *correctnessSkillRepo) FindAll() ([]SkillRecord, error) { return nil, nil }
func (r *correctnessSkillRepo) Upsert(record SkillRecord) error {
	if r.records == nil {
		r.records = make(map[string]SkillRecord)
	}
	r.records[record.Name] = record
	return nil
}
func (r *correctnessSkillRepo) Delete(name string) error {
	delete(r.records, name)
	return nil
}

func TestReadSkillResourceRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "skill-a")
	siblingDir := filepath.Join(root, "skill-a-other")
	if err := os.MkdirAll(filepath.Join(skillDir, "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(siblingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "references", "ok.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	content, err := ReadSkillResource(skillDir, filepath.Join("references", "ok.txt"))
	if err != nil || content != "inside" {
		t.Fatalf("normal resource = %q, %v", content, err)
	}
	absoluteOutside := filepath.Join(root, "outside.txt")
	for _, path := range []string{
		filepath.Join("..", "outside.txt"),
		filepath.Join("..", "skill-a-other", "secret.txt"),
		absoluteOutside,
	} {
		if _, err := ReadSkillResource(skillDir, path); err == nil {
			t.Errorf("escape path %q was accepted", path)
		}
	}

	outside := filepath.Join(root, "outside.txt")
	link := filepath.Join(skillDir, "references", "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Logf("symlink unavailable, skipping symlink assertion: %v", err)
	} else if _, err := ReadSkillResource(skillDir, filepath.Join("references", "link.txt")); err == nil {
		t.Error("symlink escaping the skill directory was accepted")
	}
}

func TestDisabledSkillCannotReadOrExecute(t *testing.T) {
	skillDir := t.TempDir()
	resourcePath := filepath.Join(skillDir, "resource.txt")
	if err := os.WriteFile(resourcePath, []byte("resource"), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "executed")
	scriptPath := filepath.Join(skillDir, "script.js")
	script := fmt.Sprintf("require('fs').writeFileSync(%q, 'executed')", marker)
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}

	manager := NewSkillsManager(t.TempDir(), &correctnessSkillRepo{})
	manager.skills["disabled"] = &Skill{SkillMetadata: SkillMetadata{Name: "disabled"}, Path: skillDir, Enabled: false}
	manager.skills["enabled"] = &Skill{SkillMetadata: SkillMetadata{Name: "enabled"}, Path: skillDir, Enabled: true}

	if _, err := manager.ReadResource("disabled", "resource.txt"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled resource read error = %v", err)
	}
	args := `{"skill_name":"disabled","script_path":"script.js"}`
	if _, err := manager.executeScript(robotctx.RobotContext{}, args); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled script execution error = %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("disabled script produced side effect, stat error = %v", err)
	}
	if err := manager.Enable("disabled"); err != nil {
		t.Fatal(err)
	}
	content, err := manager.ReadResource("disabled", "resource.txt")
	if err != nil || content != "resource" {
		t.Fatalf("re-enabled resource = %q, %v", content, err)
	}
}
