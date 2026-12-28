# 11. Menu de IA e exportação da skill

- `sc --help` lista `ai` com a descrição “Use o sc com seu agente de IA”. `sc ai` mostra os subcomandos `action`, `mcp` e `skill`.
- `sc ai action` e `sc ai mcp` reutilizam os comandos existentes. As formas `sc ia`, `sc action` e `sc mcp` continuam aceitas por compatibilidade.
- `sc ai skill` imprime um único `SKILL.md` portátil no stdout, com instruções, referências e exemplos embutidos no executável. O comando funciona fora do repositório sem consultar o perfil, gravar arquivos ou acessar a rede. A descrição orienta salvar a saída no arquivo de skill do agente.
- A documentação usa os comandos sob `sc ai` e inclui as instruções de instalação da skill em agentes que leem `SKILL.md`.
- Valide a hierarquia, exportação em diretório vazio, frontmatter e exemplo OpenShift, compatibilidade do MCP por stdio e validação YAML nos dois caminhos.

## Validação

- A suíte com detector de corridas, `go vet`, lint e builds para macOS/arm64 e Linux/amd64 passaram.
- A CLI testou os menus, a validação YAML nas duas entradas e sessões MCP simultâneas pelos caminhos novo e legado.
- A skill foi exportada fora do checkout com perfil ausente, validada e descoberta pelo Codex em um projeto temporário. Os exemplos extraídos permitiram validar a amostra OpenShift offline e preservaram a definição do catálogo.
