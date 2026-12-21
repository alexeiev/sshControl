# Como contribuir com o sshControl

Este guia descreve o fluxo de contribuições externas para o `sc`. Os mantenedores podem consultar as etapas de ativação ao final do guia.

## Comece pelo seu fork

Abra PRs de funcionalidades, correções e documentação para a branch `dev` do repositório oficial. Os mantenedores integram as mudanças de `dev` em `main` em PRs próprios.

Para mudanças que afetam o uso da CLI ou o formato da configuração, vale abrir uma [issue](https://github.com/alexeiev/sshControl/issues) ou um PR em rascunho para alinhar o comportamento antes de concluir a implementação.

Instale Git e use o patch mais recente da série do Go indicada em [`go.mod`](go.mod). Faça um fork no GitHub e substitua `SEU_USUARIO` pelo seu usuário nos comandos abaixo.

```bash
git clone https://github.com/SEU_USUARIO/sshControl.git
cd sshControl
git remote add upstream https://github.com/alexeiev/sshControl.git
git fetch upstream
git switch --no-track -c feat/minha-funcionalidade upstream/dev
```

`origin` aponta para o seu fork. `upstream` aponta para o repositório oficial e fornece a versão atual de `dev`.

## Siga os padrões do projeto

- Mantenha o PR focado em uma mudança. Use `gofmt` nos arquivos Go alterados e escreva comentários e mensagens ao usuário em português. Siga os títulos usados no histórico, como `feat(cli): Adiciona opção de saída` e `fix(sftp): Corrige caminho remoto`.
- Consulte [`main.go`](main.go) e o fluxo correspondente em [`cmd/`](cmd/) ao alterar comandos ou flags. Quando aplicável, cubra tanto aliases do YAML quanto endereços diretos como `user@host:port`.
- Ao alterar a configuração, mantenha compatibilidade com arquivos YAML existentes. Para campos novos, atualize o modelo em [`config/init.go`](config/init.go) e a migração em [`config/migrate.go`](config/migrate.go).
- Ao alterar a listagem de hosts, verifique que os hosts com a tag `autocreated` continuam ocultos na TUI e disponíveis pela CLI.
- Inclua testes quando alterar comportamento. Para comandos e opções novos, atualize os exemplos do [README](README.md) e a ajuda ou o manual `sc man`, conforme o caso.

## Valide e abra o PR

Antes de abrir ou atualizar o PR, rode a suíte localmente, compile o binário para o seu sistema e execute a CLI a partir da raiz do repositório. O alvo `build-local` requer `make`.

```bash
go test -race ./...
make build-local
./bin/local/sc --help
./bin/local/sc --version
git diff --check upstream/dev
```

Use `./bin/local/sc` para testar também o comando, a TUI ou a configuração que você alterou. Para fluxos que usam SSH, use um host de teste. Inclua no PR os comandos e resultados obtidos com o binário local.

Se tiver o `golangci-lint` instalado, rode `golangci-lint run --new-from-rev=upstream/dev` para verificar novos apontamentos em relação à base do PR. A [seção de CI no README](README.md#qualidade-e-segurança-na-ci) indica a versão da ferramenta e como rodar o `govulncheck` localmente.

Após revisar e fazer os commits, envie a branch para o fork.

```bash
git push -u origin feat/minha-funcionalidade
```

No GitHub, selecione `alexeiev/sshControl:dev` como **base** e a branch do seu fork como **compare**. Inclua os itens abaixo na descrição.

- Qual problema a mudança resolve e qual é o comportamento esperado.
- Como testar, incluindo comandos executados e resultados. Se houver mudança na TUI ou na saída da CLI, inclua uma captura ou um exemplo com dados fictícios.
- Quais flags, valores padrão ou campos de configuração mudam e o impacto para quem já usa a ferramenta, quando aplicável.
- A issue relacionada, se houver.

Nos PRs para `dev`, a CI valida o resultado do merge com a base. O check `Go Test` roda a suíte Go com detector de corridas, compila o binário e executa `--help` e `--version`. O check `Golangci-lint` verifica o diff e novos apontamentos de lint, e o `Govulncheck` analisa vulnerabilidades alcançáveis. O CodeQL e a validação do instalador também rodam nesse fluxo.

Quando a CI obrigatória termina com falha, o GitHub fecha o PR automaticamente e publica um comentário com o link para a execução. Corrija a falha, atualize a branch do seu fork e abra um novo PR para `dev`. Quando os checks obrigatórios passam, o PR fica aberto para um mantenedor revisar e aprovar. A primeira execução de um PR externo pode aguardar autorização de um mantenedor, conforme a configuração do GitHub Actions.

## Mantenha o PR atualizado

Se a base avançar durante a revisão, traga a versão mais recente de `dev` para a branch do PR.

```bash
git switch feat/minha-funcionalidade
git fetch upstream
git merge upstream/dev
```

Se o Git apontar conflitos, use `git status` para localizar os arquivos. Resolva cada conflito considerando tanto a mudança do PR quanto o comportamento que já está em `dev`. Marque os arquivos resolvidos com `git add` e finalize com `git merge --continue`. Se precisar desfazer a tentativa antes de concluir o merge, use `git merge --abort`.

O GitHub bloqueia o merge e aguarda a resolução de conflitos antes de executar os workflows de PR. Depois de resolver os conflitos, rode novamente a validação local e execute `git push` para atualizar a branch. Se o PR continuar aberto, o GitHub o atualiza automaticamente. Se a CI já o fechou, abra um novo PR. Se a atualização alterar o conteúdo revisado, peça uma nova revisão. [Execução de workflows em pull requests](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request)

## Adoção do fluxo pelos mantenedores

1. **Prepare a base.** Integre esta configuração em `main` e sincronize a `dev` existente por *fast-forward* enquanto ela for ancestral de `main`. Se as branches divergirem, integre `main` em `dev` e revise as mudanças antes de liberar a base para contribuições.
2. **Valide os workflows em `dev`.** Abra um PR de teste a partir de um fork e confirme que os checks de [CI](.github/workflows/ci.yml), [CodeQL](.github/workflows/codeql.yml) e [validação do instalador](.github/workflows/test-install.yml) aparecem no PR. Reserve as tags `v*` para releases de commits integrados em `main`. Um push ou PR para `dev` roda validações, e o [workflow de release](.github/workflows/release.yml) rejeita tags de commits que ainda não fazem parte de `main`.
3. **Proteja `dev`.** Em **Settings → Rules → Rulesets**, exija PR, uma aprovação de mantenedor, resolução das conversas e nova aprovação quando houver mudanças que invalidem a revisão. Bloqueie force pushes e exclusão da branch. Exija os checks `Go Test`, `Golangci-lint` e `Govulncheck` e habilite **Require branches to be up to date before merging**. Use os nomes exibidos pelo GitHub na execução de teste. Inclua os checks do instalador e do CodeQL entre os obrigatórios após confirmar que são reportados nos PRs externos. [Regras de proteção do GitHub](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
4. **Revise e integre.** Confira o escopo do PR, os padrões do projeto e a cobertura dos caminhos afetados. Faça o merge quando o GitHub indicar que a branch está atualizada, os conflitos foram resolvidos, a revisão foi aprovada e os checks obrigatórios passaram. Ao promover `dev` para `main`, use um commit de merge para manter o histórico compartilhado entre as branches. Se entrar uma correção diretamente em `main`, integre-a de volta em `dev` para que os próximos PRs partam da base atualizada.
