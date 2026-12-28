package actions

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func expectCatalogFile(t *testing.T, path, content string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != content {
		t.Fatalf("arquivo %q = %q, %v; esperava %q", path, data, err, content)
	}
}

func expectCatalogVersion(t *testing.T, dir, contents, want string) {
	t.Helper()
	version, err := InstalledDefinitionVersion(dir, sha256.Sum256([]byte(contents)))
	if err != nil || version != want {
		t.Fatalf("versão da revisão = %q, %v; esperava %q", version, err, want)
	}
}

func TestUpdateDefinitionBacksUpVersionAndRevokesOnlyItsApproval(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	const rolePath = "mcp_roles/linux-fleet.yaml"
	const role = "# vínculo do perfil\nhost: alpha\n"
	writeProfileFile(t, dir, rolePath, role)
	previous := minimalAction + "effect: read\n"
	next := strings.Replace(previous, "Mostra a carga média", "Exibe a carga média", 1)
	oldPath, err := InstallVersionedDefinition(dir, []byte(previous), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	expectCatalogFile(t, oldPath, previous)
	expectCatalogVersion(t, dir, previous, "1.0.0")
	expectCatalogVersion(t, dir, previous+"# edição local\n", "")
	expectCatalogVersion(t, dir, next, "")
	if err := Enable(dir, resolveTestAction(t, dir, testInstallID), true); err != nil {
		t.Fatal(err)
	}
	const otherID = "openshift.node_usage"
	if err := Enable(dir, resolveTestAction(t, dir, otherID), false); err != nil {
		t.Fatal(err)
	}
	before, err := ReadApprovals(dir)
	if err != nil {
		t.Fatal(err)
	}

	path, backup, err := UpdateDefinition(dir, []byte(next), sha256.Sum256([]byte(previous)), "1.1.0")
	if err != nil || path != oldPath || backup != filepath.Join(dir, actionBackupsDir, "linux.health_v1.0.0.yaml") {
		t.Fatalf("atualização = %q, %q, %v", path, backup, err)
	}
	expectCatalogFile(t, path, next)
	expectCatalogFile(t, backup, previous)
	expectCatalogFile(t, filepath.Join(dir, rolePath), role)
	expectCatalogVersion(t, dir, previous, "1.0.0")
	expectCatalogVersion(t, dir, next, "1.1.0")
	for _, filename := range []string{backup, path, filepath.Join(dir, "mcp", catalogVersionsDir, versionRecordName(sha256.Sum256([]byte(next))))} {
		info, err := os.Stat(filename)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			t.Fatalf("modo de %q = %v, %v; esperava arquivo regular 0600", filename, info, err)
		}
	}
	after, err := ReadApprovals(dir)
	if err != nil || len(after) != 1 || after[otherID] != before[otherID] {
		t.Fatalf("aprovações antes = %v; depois = %v, %v", before, after, err)
	}
}

func TestUpdateDefinitionKeepsLocalFilenameAndDoesNotOverwriteBackup(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	previous := minimalAction + "# edição que existe apenas localmente\n"
	writeProfileFile(t, dir, "mcp/personalizada.yml", previous)
	expectCatalogVersion(t, dir, previous, "")
	backups := filepath.Join(dir, actionBackupsDir)
	if err := os.Mkdir(backups, 0700); err != nil {
		t.Fatal(err)
	}
	const saved = "backup de uma atualização anterior"
	writeProfileFile(t, backups, "linux.health_local.yaml", saved)

	path, backup, err := UpdateDefinition(dir, []byte(minimalAction), sha256.Sum256([]byte(previous)), "2.0.0")
	if err != nil || path != filepath.Join(dir, "mcp", "personalizada.yml") || filepath.Dir(backup) != backups ||
		!strings.HasPrefix(filepath.Base(backup), "linux.health_local_") || filepath.Ext(backup) != ".yaml" {
		t.Fatalf("atualização de cópia local = %q, %q, %v", path, backup, err)
	}
	expectCatalogFile(t, backup, previous)
	expectCatalogFile(t, filepath.Join(backups, "linux.health_local.yaml"), saved)
	expectCatalogFile(t, path, minimalAction)
	expectCatalogVersion(t, dir, minimalAction, "2.0.0")
}

func TestUpdateDefinitionCanInitializePrivateRolesDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "mcp"), 0700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, dir, testInstalledAction, minimalAction)
	updated := minimalAction + "# ajustes da publicação\n"
	path, backup, err := UpdateDefinition(dir, []byte(updated), sha256.Sum256([]byte(minimalAction)), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	expectCatalogFile(t, path, updated)
	expectCatalogFile(t, backup, minimalAction)
	info, err := os.Lstat(filepath.Join(dir, "mcp_roles"))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatalf("diretório de vínculos = %v, %v; esperava 0700", info, err)
	}
	if _, err := os.Lstat(approvalPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("atualização criou arquivo de aprovação: %v", err)
	}
}

func TestUpdateDefinitionRejectsInvalidOrUnconfirmedRevisions(t *testing.T) {
	const updated = minimalAction + "# atualização do catálogo\n"
	for _, tc := range []struct {
		name, current, expected, updated, duplicate, want string
	}{
		{name: "origem alterada", current: minimalAction + "# edição local\n", expected: minimalAction, updated: updated, want: "mudou"},
		{name: "mesmos bytes", current: minimalAction, expected: minimalAction, updated: minimalAction, want: "mesmos bytes"},
		{name: "nova inválida", current: minimalAction, expected: minimalAction, updated: updated + "campo_desconhecido: 1\n", want: "nova definição inválida"},
		{name: "local inválida", current: minimalAction + "campo_desconhecido: 1\n", expected: minimalAction + "campo_desconhecido: 1\n", updated: updated, want: "definição local de \"linux.health\" inválida"},
		{name: "duplicata válida", current: minimalAction, expected: minimalAction, updated: updated, duplicate: minimalAction, want: "ambíguo"},
		{name: "duplicata inválida", current: minimalAction, expected: minimalAction, updated: updated, duplicate: minimalAction + "campo_desconhecido: 1\n", want: "ambíguo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
			writeProfileFile(t, dir, testInstalledAction, tc.current)
			if tc.duplicate != "" {
				writeProfileFile(t, dir, "mcp/duplicata.yml", tc.duplicate)
			}
			path, backup, err := UpdateDefinition(dir, []byte(tc.updated), sha256.Sum256([]byte(tc.expected)), "2.0.0")
			if err == nil || !strings.Contains(err.Error(), tc.want) || path != "" || backup != "" {
				t.Fatalf("atualização não confirmada = %q, %q, %v; esperava %q", path, backup, err, tc.want)
			}
			expectCatalogFile(t, filepath.Join(dir, testInstalledAction), tc.current)
			if _, err := os.Lstat(filepath.Join(dir, actionBackupsDir)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("criou backup sem confirmação válida: %v", err)
			}
		})
	}
}

func TestUpdateDefinitionRejectsLinksWithoutWritingTargets(t *testing.T) {
	t.Run("pasta de backup", func(t *testing.T) {
		dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
		writeProfileFile(t, dir, testInstalledAction, minimalAction)
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, actionBackupsDir)); err != nil {
			t.Fatal(err)
		}
		_, backup, err := UpdateDefinition(dir, []byte(minimalAction+"# atualização\n"), sha256.Sum256([]byte(minimalAction)), "1.0.0")
		if err == nil || backup != "" || !strings.Contains(err.Error(), "sem link simbólico") {
			t.Fatalf("atualização por backup simbólico = %q, %v", backup, err)
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("pasta externa alterada: %v, %v", entries, err)
		}
		expectCatalogFile(t, filepath.Join(dir, testInstalledAction), minimalAction)
	})

	t.Run("definição com hard link", func(t *testing.T) {
		dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
		outside := filepath.Join(t.TempDir(), "origem.yaml")
		if err := os.WriteFile(outside, []byte(minimalAction), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(outside, filepath.Join(dir, testInstalledAction)); err != nil {
			t.Fatal(err)
		}
		_, backup, err := UpdateDefinition(dir, []byte(minimalAction+"# atualização\n"), sha256.Sum256([]byte(minimalAction)), "1.0.0")
		if err == nil || backup != "" || !strings.Contains(err.Error(), "sem links") {
			t.Fatalf("atualização por hard link = %q, %v", backup, err)
		}
		expectCatalogFile(t, outside, minimalAction)
	})

	t.Run("mcp_roles", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "mcp"), 0700); err != nil {
			t.Fatal(err)
		}
		writeProfileFile(t, dir, testInstalledAction, minimalAction)
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, "mcp_roles")); err != nil {
			t.Fatal(err)
		}
		_, backup, err := UpdateDefinition(dir, []byte(minimalAction+"# atualização\n"), sha256.Sum256([]byte(minimalAction)), "1.0.0")
		if err == nil || backup != "" || !strings.Contains(err.Error(), "sem link simbólico") {
			t.Fatalf("atualização por mcp_roles simbólico = %q, %v", backup, err)
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("criou trava ou aprovação fora do perfil: %v, %v", entries, err)
		}
	})

	t.Run("registro da nova versão", func(t *testing.T) {
		dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
		writeProfileFile(t, dir, "mcp_roles/linux-fleet.yaml", "host: alpha\n")
		writeProfileFile(t, dir, testInstalledAction, minimalAction)
		prior := resolveTestAction(t, dir, testInstallID)
		if err := Enable(dir, prior, true); err != nil {
			t.Fatal(err)
		}
		next := minimalAction + "# atualização\n"
		versions := filepath.Join(dir, "mcp", catalogVersionsDir)
		if err := os.Mkdir(versions, 0700); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "origem")
		if err := os.WriteFile(outside, []byte("preservar"), 0600); err != nil {
			t.Fatal(err)
		}
		newRevision := sha256.Sum256([]byte(next))
		if err := os.Symlink(outside, filepath.Join(versions, versionRecordName(newRevision))); err != nil {
			t.Fatal(err)
		}
		path, backup, err := UpdateDefinition(dir, []byte(next), priorDefinitionRevision(t, dir), "1.0.0")
		if err == nil || path != "" || backup == "" {
			t.Fatalf("atualização com registro indisponível = %q, %q, %v", path, backup, err)
		}
		expectCatalogFile(t, backup, minimalAction)
		expectCatalogFile(t, filepath.Join(dir, testInstalledAction), minimalAction)
		expectCatalogFile(t, outside, "preservar")
		approvals, err := ReadApprovals(dir)
		if err != nil || !approvals[testInstallID].Allows(prior, true) {
			t.Fatalf("aprovação não foi preservada antes da revogação: %v, %v", approvals, err)
		}
		if _, err := InstalledDefinitionVersion(dir, newRevision); err == nil {
			t.Fatal("leitura seguiu o link do registro")
		}
	})
}

func priorDefinitionRevision(t *testing.T, dir string) [sha256.Size]byte {
	t.Helper()
	catalog, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find(testInstallID)
	if err != nil {
		t.Fatal(err)
	}
	return entry.DefinitionRevision()
}

func TestUpdateDefinitionNeverRestoresPreviouslyApprovedBytes(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp_roles/linux-fleet.yaml", "host: alpha\n")
	path, err := InstallVersionedDefinition(dir, []byte(minimalAction), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	approved := resolveTestAction(t, dir, testInstallID)
	if err := Enable(dir, approved, true); err != nil {
		t.Fatal(err)
	}
	local := minimalAction + "# edição manual\n"
	if err := os.WriteFile(path, []byte(local), 0600); err != nil {
		t.Fatal(err)
	}
	expectCatalogVersion(t, dir, local, "")

	_, backup, err := UpdateDefinition(dir, []byte(minimalAction), sha256.Sum256([]byte(local)), "1.0.0")
	if err != nil || filepath.Base(backup) != "linux.health_local.yaml" {
		t.Fatalf("reinstalação de bytes anteriores = %q, %v", backup, err)
	}
	current := resolveTestAction(t, dir, testInstallID)
	approvals, err := ReadApprovals(dir)
	if err != nil || current.Fingerprint != approved.Fingerprint || approvals[testInstallID].Allows(current, true) {
		t.Fatalf("revisão anterior recuperou aprovação: %v, %v", approvals, err)
	}
}

func TestUpdateDefinitionSerializesConcurrentUpdates(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	path, err := InstallVersionedDefinition(dir, []byte(minimalAction), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan string, 5)
	revision := sha256.Sum256([]byte(minimalAction))
	var pending sync.WaitGroup
	for i := range cap(results) {
		content := minimalAction + fmt.Sprintf("# atualização concorrente %d\n", i)
		pending.Go(func() {
			if _, _, err := UpdateDefinition(dir, []byte(content), revision, "2.0.0"); err == nil {
				results <- content
			} else if !strings.Contains(err.Error(), "mudou") {
				t.Error(err)
			}
		})
	}
	pending.Wait()
	if len(results) != 1 {
		t.Fatalf("atualizações com sucesso = %d; esperava uma", len(results))
	}
	expectCatalogFile(t, path, <-results)
	entries, err := os.ReadDir(filepath.Join(dir, actionBackupsDir))
	if err != nil || len(entries) != 1 || entries[0].Name() != "linux.health_v1.0.0.yaml" {
		t.Fatalf("backups após concorrência = %v, %v", entries, err)
	}
}

func TestCatalogDefinitionVersionLimitLeavesRoomForBackupCollisionSuffix(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	version := "1.0." + strings.Repeat("1", 166)
	if _, err := InstallVersionedDefinition(dir, []byte(minimalAction), version+"0"); err == nil {
		t.Fatal("aceitou versão acima de 170 bytes")
	}
	if _, err := InstallVersionedDefinition(dir, []byte(minimalAction), version); err != nil {
		t.Fatal(err)
	}
	expectCatalogVersion(t, dir, minimalAction, version)
}

func TestUpdateDefinitionCanAdvanceKnownVersionWithSameBytes(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp_roles/linux-fleet.yaml", "host: alpha\n")
	path, err := InstallVersionedDefinition(dir, []byte(minimalAction), "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	approved := resolveTestAction(t, dir, testInstallID)
	if err := Enable(dir, approved, true); err != nil {
		t.Fatal(err)
	}
	revision := sha256.Sum256([]byte(minimalAction))
	for _, version := range []string{"1.2.0", "1.1.9"} {
		if _, backup, err := UpdateDefinition(dir, []byte(minimalAction), revision, version); err == nil || backup != "" ||
			!strings.Contains(err.Error(), "mesmos bytes") {
			t.Fatalf("atualização para versão igual ou menor %q = %q, %v", version, backup, err)
		}
		expectCatalogVersion(t, dir, minimalAction, "1.2.0")
		approvals, err := ReadApprovals(dir)
		if err != nil || !approvals[testInstallID].Allows(approved, true) {
			t.Fatalf("tentativa de atualizar para %q revogou aprovação: %v, %v", version, approvals, err)
		}
	}

	actualPath, backup, err := UpdateDefinition(dir, []byte(minimalAction), revision, "1.10.0")
	if err != nil || actualPath != path || filepath.Base(backup) != "linux.health_v1.2.0.yaml" {
		t.Fatalf("atualização de metadados = %q, %q, %v", actualPath, backup, err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("atualização de metadados substituiu o YAML: %v, %v", after, err)
	}
	expectCatalogFile(t, backup, minimalAction)
	expectCatalogVersion(t, dir, minimalAction, "1.10.0")
	approvals, err := ReadApprovals(dir)
	if err != nil || approvals[testInstallID].Allows(approved, true) {
		t.Fatalf("a atualização de metadados manteve a aprovação: %v, %v", approvals, err)
	}
}

func TestIsNewerCatalogVersion(t *testing.T) {
	for _, tc := range []struct {
		version, previous string
		want              bool
	}{
		{"1.9.9", "2.0.0", false},
		{"1.9.9", "1.10.1", false},
		{"1.10.0", "1.9.9", true},
		{"1.10.0", "1.10.0", false},
		{"10.0.0", "9.999.999", true},
		{"1.2.12", "1.2.11", true},
		{"1.2.12", "", false},
		{"1.2.invalid", "1.2.0", false},
		{"1.2.3", "1.02.2", false},
		{"1.2." + strings.Repeat("3", 140), "1.2." + strings.Repeat("9", 139), true},
	} {
		if got := IsNewerCatalogVersion(tc.version, tc.previous); got != tc.want {
			t.Errorf("IsNewerCatalogVersion(%q, %q) = %v; esperava %v", tc.version, tc.previous, got, tc.want)
		}
	}
}
