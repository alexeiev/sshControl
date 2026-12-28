# 08. Permissões e lista de hosts nas roles

## Contrato

- Um vínculo escolhe exatamente uma origem de alvos. `host` seleciona um alias, `hosts` seleciona uma lista não vazia de aliases distintos e `tags` seleciona hosts com todas as tags informadas. Cada alias da lista precisa ocorrer uma vez no inventário. O bloco `exclude` continua filtrando os candidatos.
- O YAML da action aceita `effect: read` ou `effect: write`. O YAML da role aceita `access: read_only` ou `access: read_write`. O SC verifica a combinação na resolução do vínculo, antes de aprovação ou conexão.

| Acesso da role | Efeito omitido | `read` | `write` |
| --- | --- | --- | --- |
| Omitido | Permite | Permite | Bloqueia |
| `read_only` | Bloqueia | Permite | Bloqueia |
| `read_write` | Bloqueia | Permite | Permite |

- Os campos `hosts` e `access` da role e o efeito declarado da action integram a aprovação do plano. Arquivos legados que omitem os campos novos conservam o formato da aprovação. O dry-run e a revisão de aprovação mostram `effect` e `access` quando declarados.
- O efeito é uma declaração do autor revisada na aprovação. A credencial do destino aplica as permissões efetivas, incluindo restrições SSH em Linux ou RBAC no OpenShift. O SC aplica a política tanto na CLI quanto no MCP.

## Aceite

- Valide a seleção explícita, a composição com exclusões, aliases inexistentes ou repetidos, combinações inválidas com `host` e `tags` e a rejeição de listas vazias.
- Teste a matriz de acesso, a compatibilidade das aprovações legadas, a revisão ao alterar o vínculo e o bloqueio de escrita na CLI e em uma sessão MCP existente.
- Em um servidor SSH local de teste que aceita apenas a consulta prevista, comprove que a restrição do destino ainda bloqueia uma tentativa de escrita. Documente a diferença entre a política do SC e as permissões do destino.

## Validação

- `go test -race ./...`, `go vet ./...`, lint e validação da skill passaram. Builds para macOS/arm64 e Linux/amd64 concluídos.
- Em um perfil temporário, a CLI preservou uma aprovação gerada pelo binário anterior e mostrou a lista explícita, o acesso, o efeito e as exclusões no dry-run.
- Em uma conversa de teste do Codex com o mesmo processo MCP, reduzir a role a `read_only` bloqueou a action de escrita em cache. Após reaprovada, a action de leitura voltou a passar pela autorização na chamada seguinte.
- O teste de integração SSH em loopback verificou a rejeição de um comando pelo servidor. Nenhum host de produção participou da validação.
