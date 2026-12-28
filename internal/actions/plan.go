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
	Exclude  roleExclusions `json:",omitzero"`
	Hosts    []string       `json:",omitempty"`
	Access   string         `json:",omitempty"`
}

type roleExclusions struct {
	Tags  []string `json:",omitempty"`
	Hosts []string `json:",omitempty"`
}

// ExcludedHost registra os motivos para retirar um candidato do plano.
type ExcludedHost struct {
	Name        string   `json:"name"`
	ByHost      bool     `json:"by_host,omitempty"`
	MatchedTags []string `json:"matched_tags,omitempty"`
}

// ResolvedAction contém o plano local antes de receber parâmetros da chamada.
type ResolvedAction struct {
	Definition    Definition
	Targets       []Destination
	PreviewArgs   []string
	Fingerprint   string
	Access        string         `json:"access,omitempty"`
	ExcludedHosts []ExcludedHost `json:"excluded_hosts,omitempty"`
	bindings      map[string]string
	profileDir    string
}

// ProfileDir retorna o caminho real do perfil usado para resolver a action.
func (r ResolvedAction) ProfileDir() string {
	return r.profileDir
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
	selections := 0
	for _, key := range slices.Sorted(maps.Keys(data)) {
		switch key {
		case "host", "jump_host":
			value, ok := nonemptyText(data[key])
			if !ok {
				return roleBinding{}, fmt.Errorf("%s deve ser um texto não vazio e sem NUL", key)
			}
			if key == "host" {
				role.Host = value
				selections++
			} else {
				role.JumpHost = value
			}
		case "hosts", "tags":
			values, ok := data[key].([]any)
			if !ok || len(values) == 0 {
				return roleBinding{}, fmt.Errorf("%s deve ser uma lista não vazia de textos", key)
			}
			texts, err := decodeRoleTextList(key, values)
			if err != nil {
				return roleBinding{}, err
			}
			selections++
			if key == "hosts" {
				role.Hosts = texts
			} else {
				role.Tags = texts
			}
		case "access":
			access, ok := data[key].(string)
			if !ok || (access != "read_only" && access != "read_write") {
				return roleBinding{}, errors.New("access deve ser read_only ou read_write")
			}
			role.Access = access
		case "exclude":
			exclusions, err := decodeRoleExclusions(data[key])
			if err != nil {
				return roleBinding{}, err
			}
			role.Exclude = exclusions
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
	if selections != 1 {
		return roleBinding{}, errors.New("o vínculo deve declarar exatamente um entre host, hosts e tags")
	}
	return role, nil
}

func decodeRoleExclusions(raw any) (roleExclusions, error) {
	data, ok := raw.(map[string]any)
	if !ok {
		return roleExclusions{}, errors.New("exclude deve ser um mapa")
	}
	var exclusions roleExclusions
	for _, key := range slices.Sorted(maps.Keys(data)) {
		path := "exclude." + key
		switch key {
		case "tags", "hosts":
			values, ok := data[key].([]any)
			if !ok {
				return roleExclusions{}, fmt.Errorf("%s deve ser uma lista de textos", path)
			}
			texts, err := decodeRoleTextList(path, values)
			if err != nil {
				return roleExclusions{}, err
			}
			if key == "tags" {
				exclusions.Tags = texts
			} else {
				exclusions.Hosts = texts
			}
		default:
			return roleExclusions{}, fmt.Errorf("campo desconhecido %q", path)
		}
	}
	return exclusions, nil
}

func decodeRoleTextList(path string, values []any) ([]string, error) {
	// Uma lista vazia fica nil para omitir as exclusões vazias da aprovação.
	var texts []string
	for _, value := range values {
		text, ok := nonemptyText(value)
		if !ok {
			return nil, fmt.Errorf("cada item de %s deve ser um texto não vazio e sem NUL", path)
		}
		texts = append(texts, text)
	}
	return texts, nil
}

func nonemptyText(raw any) (string, bool) {
	value, ok := raw.(string)
	return value, ok && strings.TrimSpace(value) != "" && !strings.ContainsRune(value, 0)
}

func (role roleBinding) validateEffect(effect string) error {
	switch effect {
	case "":
		if role.Access != "" {
			return fmt.Errorf("a action deve declarar effect para o vínculo com access %q", role.Access)
		}
	case "write":
		if role.Access != "read_write" {
			return errors.New("effect: write exige access: read_write no vínculo")
		}
	case "read":
	default:
		return fmt.Errorf("effect inválido: %q", effect)
	}
	return nil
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
	if err := role.validateEffect(entry.Definition.Effect); err != nil {
		return ResolvedAction{}, fmt.Errorf("vínculo %q: %w", entry.Definition.Target, err)
	}
	args, err := entry.Definition.commandArguments(role.Values, nil)
	if err != nil {
		return ResolvedAction{}, err
	}
	targets, excluded, err := role.resolveTargets(root, cfg)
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
		Definition: entry.Definition, Targets: targets, PreviewArgs: args, ExcludedHosts: excluded, Access: role.Access,
		Fingerprint: fmt.Sprintf("%x", sha256.Sum256(data)), bindings: role.Values, profileDir: root,
	}, nil
}

func (role roleBinding) selectHosts(cfg *config.ConfigFile) ([]config.Host, error) {
	if role.Host != "" {
		host := cfg.FindHost(role.Host)
		if host == nil {
			return nil, fmt.Errorf("alias %q não encontrado no inventário", role.Host)
		}
		return []config.Host{*host}, nil
	}
	if len(role.Hosts) == 0 {
		return cfg.FindHostsByTags(role.Tags), nil
	}

	inventory := make(map[string][]config.Host, len(cfg.Hosts))
	for _, host := range cfg.Hosts {
		inventory[host.Name] = append(inventory[host.Name], host)
	}
	seen := make(map[string]bool, len(role.Hosts))
	hosts := make([]config.Host, 0, len(role.Hosts))
	for _, alias := range role.Hosts {
		if seen[alias] {
			return nil, fmt.Errorf("alias duplicado na seleção: %q", alias)
		}
		seen[alias] = true
		matches := inventory[alias]
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("alias %q não encontrado no inventário", alias)
		case 1:
			hosts = append(hosts, matches[0])
		default:
			return nil, fmt.Errorf("alias %q ambíguo no inventário", alias)
		}
	}
	return hosts, nil
}

func (role roleBinding) resolveTargets(profileDir string, cfg *config.ConfigFile) ([]Destination, []ExcludedHost, error) {
	hosts, err := role.selectHosts(cfg)
	if err != nil {
		return nil, nil, err
	}
	if len(hosts) == 0 {
		return nil, nil, errors.New("o vínculo não seleciona nenhum host")
	}
	hosts, excluded := role.Exclude.filter(hosts)
	if len(hosts) == 0 {
		return nil, nil, errors.New("as exclusões do vínculo removem todos os hosts selecionados")
	}
	if len(hosts) > maxTargets {
		return nil, nil, fmt.Errorf("o vínculo seleciona %d hosts, acima do limite de %d", len(hosts), maxTargets)
	}
	user := cfg.GetEffectiveUser(nil)
	if user == nil || strings.TrimSpace(user.Name) == "" {
		return nil, nil, errors.New("nenhum usuário SSH efetivo no perfil")
	}
	var jump *Endpoint
	if role.JumpHost != "" {
		host := cfg.ResolveJumpHost(role.JumpHost)
		if host == nil {
			return nil, nil, fmt.Errorf("jump host %q não encontrado no perfil", role.JumpHost)
		}
		endpoint := Endpoint{Name: host.Name, Host: host.Host, Port: host.Port, User: host.User, Keys: profileKeyPaths(profileDir, cfg.GetJumpHostSSHKeys(host))}
		if err := validateEndpoint(endpoint); err != nil {
			return nil, nil, fmt.Errorf("jump host: %w", err)
		}
		jump = &endpoint
	}
	slices.SortFunc(hosts, func(a, b config.Host) int { return strings.Compare(a.Name, b.Name) })
	targets := make([]Destination, 0, len(hosts))
	for _, host := range hosts {
		alsoExcluded := slices.ContainsFunc(excluded, func(entry ExcludedHost) bool {
			return entry.Name == host.Name
		})
		if alsoExcluded || (len(targets) > 0 && targets[len(targets)-1].Name == host.Name) {
			return nil, nil, fmt.Errorf("alias duplicado na seleção: %q", host.Name)
		}
		endpoint := Endpoint{Name: host.Name, Host: host.Host, Port: host.Port, User: user.Name, Keys: profileKeyPaths(profileDir, cfg.GetSSHKeys(user.Name))}
		if err := validateEndpoint(endpoint); err != nil {
			return nil, nil, err
		}
		targets = append(targets, Destination{Endpoint: endpoint, Jump: jump})
	}
	return targets, excluded, nil
}

func (exclusions roleExclusions) filter(hosts []config.Host) ([]config.Host, []ExcludedHost) {
	if len(exclusions.Hosts) == 0 && len(exclusions.Tags) == 0 {
		return hosts, nil
	}
	var excluded []ExcludedHost
	retained := hosts[:0]
	for _, host := range hosts {
		entry := ExcludedHost{Name: host.Name, ByHost: slices.Contains(exclusions.Hosts, host.Name)}
		for _, tag := range exclusions.Tags {
			if host.HasTag(tag) {
				entry.MatchedTags = append(entry.MatchedTags, tag)
			}
		}
		if entry.ByHost || len(entry.MatchedTags) > 0 {
			excluded = append(excluded, entry)
		} else {
			retained = append(retained, host)
		}
	}
	slices.SortStableFunc(excluded, func(a, b ExcludedHost) int { return strings.Compare(a.Name, b.Name) })
	return retained, excluded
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
	return r.PlanForHosts(provided, nil)
}

// PlanForHosts aplica um filtro à chamada de leitura. Nil mantém todos os alvos resolvidos.
func (r ResolvedAction) PlanForHosts(provided map[string]int, hosts []string) (ExecutionPlan, error) {
	targets, err := r.targetsForHosts(hosts)
	if err != nil {
		return ExecutionPlan{}, err
	}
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
	return ExecutionPlan{ActionID: r.Definition.ID, Targets: targets, Args: args,
		Parameters: parameters, Output: r.Definition.Output, Timeout: timeout}, nil
}

func (r ResolvedAction) targetsForHosts(hosts []string) ([]Destination, error) {
	if hosts == nil {
		return r.Targets, nil
	}
	if r.Definition.Effect != "read" {
		return nil, errors.New("o filtro de hosts exige effect: read")
	}
	if len(hosts) == 0 {
		return nil, errors.New("o filtro de hosts deve conter ao menos um alias")
	}

	selected := make(map[string]bool, len(hosts))
	for _, alias := range hosts {
		if _, ok := nonemptyText(alias); !ok {
			return nil, errors.New("cada alias do filtro de hosts deve ser um texto não vazio e sem NUL")
		}
		if selected[alias] {
			return nil, fmt.Errorf("alias duplicado no filtro de hosts: %q", alias)
		}
		selected[alias] = true
	}
	targets := make([]Destination, 0, len(r.Targets))
	for _, target := range r.Targets {
		if selected[target.Name] {
			targets = append(targets, target)
			delete(selected, target.Name)
		}
	}
	for _, alias := range hosts {
		if selected[alias] {
			return nil, fmt.Errorf("alias %q não faz parte dos alvos do plano", alias)
		}
	}
	return targets, nil
}
