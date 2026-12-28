# 14. Consulta de versão, autoria e TUI do catálogo

1. A abertura do menu principal verifica a tag da publicação oficial em segundo plano, inclusive com o cache dentro do prazo. Quando há índice local, uma consulta leve ao redirecionamento de `latest/download/index.json` identifica a tag. Uma tag igual revalida o cache. Uma tag diferente exige baixar e validar o índice publicado nessa tag antes de gravá-lo. Se a origem falhar, preserve a cópia e as novidades pendentes. Sem cache, carregue o índice normalmente.
2. Mostre o GitHub do autor como `@usuário` na CLI, na TUI e nos READMEs das actions. Os metadados continuam armazenando o login sem o prefixo de apresentação.
3. `sc ai catalog` abre uma TUI com Bubble Tea, Bubbles e Lip Gloss quando conectado a um terminal. A tabela carrega do cache, verifica a publicação oficial em segundo plano e permite filtrar por grupo, action, autor ou estado. A inspeção exibe a versão, a definição e a role. A instalação precisa de confirmação e usa exatamente a definição inspecionada, preservando o fluxo local de aprovação. `list`, `show` e `install` continuam disponíveis.

## Aceite

- [x] Verificar tag igual e diferente com cache recente, URL de release inválida, falha de rede, comparação concorrente e avisos pendentes. O menu principal também atualizou um cache recente usando a publicação oficial e revalidou a mesma tag na abertura seguinte.
- [x] Verificar autoria na saída, nos READMEs locais e no catálogo público. A publicação das menções passou na [CI do catálogo](https://github.com/alexeiev/sshcontrol-mcp/actions/runs/52360575521).
- [x] Verificar abertura com e sem terminal, lista em cache offline, busca, inspeção, consulta em segundo plano e instalação com confirmação em perfil temporário. A definição gravada correspondeu aos bytes da publicação, e a instalação preservou o fluxo de aprovação local.
- [x] Reutilizar o cabeçalho visual do menu SSH e exibir as actions em tabela com colunas identificadas. Validar o layout compacto, o filtro e a preservação da linha selecionada ao redimensionar o terminal.
- [x] Separar grupo e action, mostrar a versão na inspeção, refletir o estado pelo YAML local e combinar os filtros de grupo, action, autor e estado. Validar também a releitura do perfil com `r`, inclusive sem rede.
