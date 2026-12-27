package actions

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexeiev/sshControl/config"
)

var bindingNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

type roleBinding struct {
	Host     string
	Tags     []string
	JumpHost string
	Values   map[string]string
}

// ResolvedAction contém o plano local antes de receber parâmetros da chamada.
type ResolvedAction struct {
	Definition  Definition
	Targets     []Destination
	PreviewArgs []string
	Fingerprint string
	bindings    map[string]string
}

func readRole(profileDir, name string) (roleBinding, error) {
	path := filepath.Join(profileDir, config.MCPRolesDirName, name+".yaml")
	info, err := os.Lstat(path)
	if err != nil {
		return roleBinding{}, fmt.Errorf("vínculo %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return roleBinding{}, fmt.Errorf("vínculo %q deve ser um arquivo regular", name)
	}
	file, err := os.Open(path)
	if err != nil {
		return roleBinding{}, err
	}
	defer func() { _ = file.Close() }()
	root, err := readYAMLMapping(file)
	if err != nil {
		return roleBinding{}, fmt.Errorf("%s: %w", path, err)
	}
	var data map[string]any
	if err := root.Decode(&data); err != nil {
		return roleBinding{}, fmt.Errorf("%s: %w", path, err)
	}
	role, err := decodeRole(data)
	if err != nil {
		return roleBinding{}, fmt.Errorf("%s: %w", path, err)
	}
	return role, nil
}

func decodeRole(data map[string]any) (roleBinding, error) {
	var role roleBinding
	for _, key := range slices.Sorted(maps.Keys(data)) {
		switch key {
		case "host", "jump_host":
			value, ok := nonemptyText(data[key])
			if !ok {
				return roleBinding{}, fmt.Errorf("%s deve ser um texto não vazio e sem NUL", key)
			}
			if key == "host" {
				role.Host = value
			} else {
				role.JumpHost = value
			}
		case "tags":
			values, ok := data[key].([]any)
			if !ok || len(values) == 0 {
				return roleBinding{}, errors.New("tags deve ser uma lista não vazia de textos")
			}
			for _, value := range values {
				tag, ok := nonemptyText(value)
				if !ok {
					return roleBinding{}, errors.New("cada item de tags deve ser um texto não vazio e sem NUL")
				}
				role.Tags = append(role.Tags, tag)
			}
		case "values":
			values, ok := data[key].(map[string]any)
			if !ok {
				return roleBinding{}, errors.New("values deve ser um mapa de textos")
			}
			role.Values = make(map[string]string, len(values))
			for _, name := range slices.Sorted(maps.Keys(values)) {
				value, ok := nonemptyText(values[name])
				if !ok || !bindingNamePattern.MatchString(name) {
					return roleBinding{}, fmt.Errorf("values.%s: nome ou texto inválido", name)
				}
				role.Values[name] = value
			}
		default:
			return roleBinding{}, fmt.Errorf("campo desconhecido %q", key)
		}
	}
	if (role.Host == "") == (len(role.Tags) == 0) {
		return roleBinding{}, errors.New("o vínculo deve declarar exatamente um entre host e tags")
	}
	return role, nil
}

func nonemptyText(raw any) (string, bool) {
	value, ok := raw.(string)
	return value, ok && strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

// Resolve vincula a action exclusivamente a aliases e tags do perfil local.
func (entry Entry) Resolve(profileDir string, cfg *config.ConfigFile) (ResolvedAction, error) {
	root, err := filepath.Abs(profileDir)
	if err != nil {
		return ResolvedAction{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return ResolvedAction{}, err
	}
	role, err := readRole(root, entry.Definition.Target)
	if err != nil {
		return ResolvedAction{}, err
	}
	args, err := entry.Definition.commandArguments(role.Values, nil)
	if err != nil {
		return ResolvedAction{}, err
	}
	targets, err := role.resolveTargets(root, cfg)
	if err != nil {
		return ResolvedAction{}, err
	}

	// Os caminhos das chaves integram o escopo aprovado, sem entrar na prévia.
	keys := make([][]string, 0, len(targets)+1)
	for _, target := range targets {
		keys = append(keys, target.Keys)
	}
	if targets[0].Jump != nil {
		keys = append(keys, targets[0].Jump.Keys)
	}
	data, err := json.Marshal(struct {
		Profile  string
		Revision [sha256.Size]byte
		Role     roleBinding
		Targets  []Destination
		Keys     [][]string
	}{root, entry.revision, role, targets, keys})
	if err != nil {
		return ResolvedAction{}, err
	}
	return ResolvedAction{
		Definition: entry.Definition, Targets: targets, PreviewArgs: args,
		Fingerprint: fmt.Sprintf("%x", sha256.Sum256(data)), bindings: role.Values,
	}, nil
}

func (role roleBinding) resolveTargets(profileDir string, cfg *config.ConfigFile) ([]Destination, error) {
	var hosts []config.Host
	if role.Host != "" {
		host := cfg.FindHost(role.Host)
		if host == nil {
			return nil, fmt.Errorf("alias %q não encontrado no inventário", role.Host)
		}
		hosts = []config.Host{*host}
	} else {
		hosts = cfg.FindHostsByTags(role.Tags)
	}
	if len(hosts) == 0 {
		return nil, errors.New("o vínculo não seleciona nenhum host")
	}
	if len(hosts) > maxTargets {
		return nil, fmt.Errorf("o vínculo seleciona %d hosts, acima do limite de %d", len(hosts), maxTargets)
	}
	user := cfg.GetEffectiveUser(nil)
	if user == nil || strings.TrimSpace(user.Name) == "" {
		return nil, errors.New("nenhum usuário SSH efetivo no perfil")
	}
	var jump *Endpoint
	if role.JumpHost != "" {
		host := cfg.ResolveJumpHost(role.JumpHost)
		if host == nil {
			return nil, fmt.Errorf("jump host %q não encontrado no perfil", role.JumpHost)
		}
		endpoint := Endpoint{Name: host.Name, Host: host.Host, Port: host.Port, User: host.User, Keys: profileKeyPaths(profileDir, cfg.GetJumpHostSSHKeys(host))}
		if err := validateEndpoint(endpoint); err != nil {
			return nil, fmt.Errorf("jump host: %w", err)
		}
		jump = &endpoint
	}
	slices.SortFunc(hosts, func(a, b config.Host) int { return strings.Compare(a.Name, b.Name) })
	targets := make([]Destination, 0, len(hosts))
	for _, host := range hosts {
		if len(targets) > 0 && targets[len(targets)-1].Name == host.Name {
			return nil, fmt.Errorf("alias duplicado na seleção: %q", host.Name)
		}
		endpoint := Endpoint{Name: host.Name, Host: host.Host, Port: host.Port, User: user.Name, Keys: profileKeyPaths(profileDir, cfg.GetSSHKeys(user.Name))}
		if err := validateEndpoint(endpoint); err != nil {
			return nil, err
		}
		targets = append(targets, Destination{Endpoint: endpoint, Jump: jump})
	}
	return targets, nil
}

func profileKeyPaths(profileDir string, keys []string) []string {
	for i, key := range keys {
		if key != "" && !filepath.IsAbs(key) {
			keys[i] = filepath.Join(profileDir, key)
		}
	}
	return keys
}

func validateEndpoint(endpoint Endpoint) error {
	if strings.TrimSpace(endpoint.Name) == "" || strings.TrimSpace(endpoint.Host) == "" || strings.TrimSpace(endpoint.User) == "" ||
		endpoint.Port < 1 || endpoint.Port > 65535 {
		return fmt.Errorf("endereço SSH inválido para %q (nome, host, porta ou usuário)", endpoint.Name)
	}
	return nil
}

func (r ResolvedAction) Plan(provided map[string]int) (ExecutionPlan, error) {
	parameters, err := r.Definition.ResolveParameters(provided)
	if err != nil {
		return ExecutionPlan{}, err
	}
	args, err := r.Definition.commandArguments(r.bindings, parameters)
	if err != nil {
		return ExecutionPlan{}, err
	}
	timeout, err := r.Definition.deadline()
	if err != nil {
		return ExecutionPlan{}, err
	}
	return ExecutionPlan{ActionID: r.Definition.ID, Targets: r.Targets, Args: args,
		Parameters: parameters, Output: r.Definition.Output, Timeout: timeout}, nil
}
