# 15. Atualização de actions do catálogo

- O identificador `grupo.action` permanece estável. A versão da publicação vem dos metadados. O catálogo pode publicar um histórico por action no asset `<id>.changes.txt` da mesma release, com até 32 KiB de texto UTF-8. O `index.json` continua na versão atual do esquema. Releases antigas podem não fornecer histórico.
- A instalação registra a versão associada aos bytes exatos do YAML. O catálogo oferece atualização quando a definição local difere da publicação. A inspeção mostra a versão conhecida, as notas e os YAMLs novo e de exemplo de vínculo. Uma cópia local sem versão reconhecida é apresentada como local.
- A confirmação substitui somente a definição inspecionada e exige que a cópia anterior tenha a mesma revisão observada. O backup fica em `mcp_backups/`, com `_v<versão>` ou `_local` no nome. A atualização preserva o vínculo e exige nova aprovação para executar a nova definição.
- O catálogo valida o incremento da versão e a entrada do histórico na CI quando o conteúdo distribuído muda.

## Aceite

- [x] Inspeção da publicação com e sem histórico e compatibilidade com índices existentes.
- [x] Confirmação explícita, backup com versão ou identificação local, proteção contra mudanças concorrentes e nova aprovação. Versões publicadas mais recentes com YAML idêntico atualizam somente o registro de versão e seguem o mesmo fluxo de backup e aprovação.
- [x] Teste do catálogo e do fluxo interativo em perfil temporário na CLI e na TUI. A geração local dos assets públicos validou os dois históricos iniciais.
