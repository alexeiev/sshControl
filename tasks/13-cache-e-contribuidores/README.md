# 13. Cache, novidades e contribuidores do catálogo

## Contrato

- O SC mantém o último índice oficial validado no diretório de cache do usuário, em `sshControl/catalog.json` sob o caminho retornado por `os.UserCacheDir`. O cache é comum aos perfis. Uma consulta normal reaproveita o índice por até 24 horas. Se o índice estiver vencido e a consulta falhar, a última cópia válida continua disponível.
- `sc ai catalog list` usa esse cache e avisa em stderr ao exibir uma cópia vencida após falha da consulta. `sc ai catalog list --refresh` força uma consulta oficial e retorna erro se ela falhar, preservando a cópia anterior. `show` e `install` continuam consultando a publicação atual.
- Ao abrir efetivamente a TUI com `sc`, o SC verifica o cache em segundo plano. A primeira lista disponível gera um aviso de descoberta. Nas consultas seguintes, o aviso distingue IDs novos das alterações em IDs existentes. Um aviso entregue ao menu é marcado como lido. O menu permanece responsivo, e o MCP, os comandos SSH diretos e outras saídas da CLI continuam independentes dessa consulta.
- O README principal destaca os autores publicados e liga seus perfis às actions correspondentes.

## Aceite

- [x] Validar primeira consulta, validade de 24 horas, cache vencido, recuperação sem rede, índice inválido, atualização forçada e consistência entre processos.
- [x] Validar aviso inicial, novo ID, mudança de versão no mesmo ID, consumo do aviso e abertura do menu enquanto a consulta está pendente.
- [x] Conferir os créditos com o índice público vigente e documentar o fluxo e o cache.

## Validação

- Em um terminal e perfil temporários, o menu mostrou o catálogo público na primeira consulta e não repetiu o aviso na próxima abertura. A listagem funcionou com o mesmo cache em outro perfil, inclusive com a rede indisponível.
- Uma cópia de teste simulou um índice anterior com um ID a menos. O refresh detectou a diferença e o menu informou a novidade uma vez. Uma falha de refresh manteve o índice anterior.
- Testes Go cobrem a validade do índice, a confirmação dos avisos, atualizações concorrentes, links no cache, cancelamento e navegação durante a consulta.
- Créditos conferidos na [publicação do catálogo](https://github.com/alexeiev/sshcontrol-mcp/releases/tag/catalog-8a2378979a04b12736dbc5c238abf5f884c17180).
