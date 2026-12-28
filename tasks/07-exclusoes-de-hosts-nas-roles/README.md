# 07. Exclusões de hosts nas roles

## Contrato

- Um vínculo seleciona um alias com `host` ou hosts com todas as tags informadas em `tags`, como antes. O mapa opcional `exclude` aceita listas de texto em `tags` e `hosts`.
- Entre os candidatos à execução, aplique a exclusão por qualquer tag indicada ou por alias exato. Use a mesma comparação de tags do inventário. Mostre os dois motivos se ambos se aplicarem ao host.
- Aplique o filtro antes de validar os destinos e o limite de alvos. Informe quando as exclusões deixam a seleção vazia.
- As regras preenchidas integram a aprovação do plano. Vínculos sem exclusões ou com listas vazias preservam suas aprovações existentes. A recarga em MCP continua exigindo a definição YAML publicada e a aprovação MCP do plano vigente.

## Interface e aceite

- O plano resolvido fornece `ExcludedHosts []ExcludedHost`. Cada item tem `Name`, `ByHost` e `MatchedTags`. A prévia de terminal e de aprovação lista nomes e motivos. A prévia JSON usa `excluded_hosts`, omitido quando nenhum candidato foi excluído.
- Testes cobrem os filtros isolados e combinados, a validação do YAML, a ordem de aplicação, o plano sem alvos e a aprovação antes e depois da alteração.
- Valide a prévia com um perfil fictício. Em uma conexão MCP existente, confirme o bloqueio até a reaprovação e a adoção do vínculo reaprovado.

## Verificação

- A suíte Go com detector de corridas, o vet, o lint e os builds para macOS arm64 e Linux amd64 passaram.
- A prévia fictícia mostrou exclusões por tag, por alias e por ambos os motivos. Planos sem alvos e aliases presentes entre retidos e excluídos foram rejeitados.
- A aprovação gravada pelo binário anterior valeu com o mapa ausente ou vazio. Na mesma conversa de teste do Codex, a alteração de exclusões bloqueou chamadas até a aprovação MCP e ficou disponível na próxima chamada após a confirmação.
