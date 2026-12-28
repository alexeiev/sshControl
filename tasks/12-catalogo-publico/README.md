# 12. Catálogo público de actions

## Contrato de distribuição v1

- O repositório público `alexeiev/sshcontrol-mcp` publica o índice em `https://github.com/alexeiev/sshcontrol-mcp/releases/latest/download/index.json`. Cada publicação usa a tag `catalog-<SHA Git completo em minúsculas>`.
- O índice JSON tem `schema_version: 1`, `release` (a tag) e `actions` (lista de entradas). Cada entrada contém os textos `id`, `version` (X.Y.Z), `description`, `effect` (read ou write), `requirements`, `author`, `action_sha256` e `role_sha256` (64 caracteres hexadecimais em minúsculas).
- A release tem, para cada ID, os assets `<id>.yaml` e `<id>.role.yaml`. A CLI deriva as URLs da origem oficial, da tag e do ID validados. O checksum é obrigatório para ambos. O YAML da action passa pelo validador do SC e deve concordar com o ID, a descrição e o efeito do índice. O vínculo fictício é apresentado para adaptação.
- O repositório guarda cada action em `catalog/<id>/`, com definição, role fictícia, README, metadados e amostras compatíveis com o validador existente. A CI verifica as amostras sem executar comandos remotos, usando a implementação do SC fixada em uma revisão conhecida. A publicação ocorre após merge em `main`.

## Entregas

- [x] Criar o [repositório público](https://github.com/alexeiev/sshcontrol-mcp) e preparar uma cópia local para desenvolvimento. Publicar Linux e OpenShift, com documentação, CI e releases imutáveis.
- [x] Adicionar `sc ai catalog list`, `show <id>` e `install <id>`. List e show funcionam sem perfil. Install grava apenas `mcp/<id>.yaml` no perfil escolhido por SCCONFIG, permite instalar somente IDs livres e mantém a aprovação interativa existente. Roles e aprovações ficam com o usuário.
- [x] Verificar os dois exemplos ponta a ponta em perfil temporário, com validação e dry-run sem SSH de produção. Conferir erros de integridade, colisão local e indisponibilidade da origem.
- A atualização em segundo plano, o cache e o destaque de autores ficam para a próxima etapa.

## Validação

- O SC baixou o índice e os assets públicos, listou as duas actions e mostrou as definições. Em um perfil temporário, instalou apenas o YAML e recusou reinstalar os IDs existentes.
- Os vínculos fictícios foram adaptados ao inventário de teste. A prévia resolveu os alvos, a aprovação interativa funcionou e o MCP anunciou as duas ferramentas sem executar SSH.
- A suíte Go com detector de corridas, lint, `go vet`, validação da skill e builds macOS/arm64 e Linux/amd64 passaram.
- A referência pública usada pelo teste Go foi fixada no commit `bb6364d`. A CI confere o campo `effect` antes de removê-lo somente da cópia de validação, pois essa revisão do SC antecede o campo. Os arquivos publicados e a execução local usam a definição completa.
- [Execução da CI pública](https://github.com/alexeiev/sshcontrol-mcp/actions/runs/52354816970) e [release imutável verificada](https://github.com/alexeiev/sshcontrol-mcp/releases/tag/catalog-8a2378979a04b12736dbc5c238abf5f884c17180).
