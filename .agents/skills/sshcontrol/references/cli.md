# CLI do sshControl

Use `sc --help`, `sc <subcomando> --help` e `sc man` para conferir a sintaxe na versão instalada. Os aliases, usuários, tags e caminhos abaixo são fictícios. Use os destinos e caminhos autorizados pelo usuário antes de abrir conexões, executar comandos, transferir arquivos ou iniciar e encerrar túneis.

## Perfil e inventário

`SCCONFIG` aponta para o diretório do perfil, que contém `config.yaml`. Se estiver vazia ou ausente, o `sc` usa `~/.sshControl`. O primeiro comando que usa o inventário pode criar ou migrar esse arquivo.

| Exemplo | Efeito |
| --- | --- |
| `SCCONFIG=/perfis/lab sc -s` | Usa o perfil indicado nesta execução e lista usuários, jump hosts e servidores cadastrados. |
| `sc -s @web @lab` | Lista os servidores com todas as tags informadas. A seção de jump hosts também aparece. |
| `sc -s @users` | Lista apenas usuários cadastrados e seus índices. |

`-u` seleciona um usuário por nome ou índice a partir de 1. Para um destino sem usuário explícito, a ordem é `-u`, `config.default_user`, primeiro usuário cadastrado. Em um endereço direto `usuario@host:porta`, o usuário explícito prevalece no destino. `-j` seleciona um jump host cadastrado por nome ou índice a partir de 1. Na conexão via salto, o jump host usa seu próprio usuário configurado.

## Conexão e execução pontual

```bash
sc
sc -u operador web-lab
sc -j bastion-lab operador@web.lab.example:2222
sc -c 'uptime' web-lab
sc -j bastion-lab -c 'uptime' -l @web @lab
sc -c 'uptime' -l ./hosts-lab.txt
```

`sc` abre o menu interativo. Um destino sem `-c` abre uma sessão SSH interativa. `-c` envia um comando remoto. No comando principal, `-l` exige `-c` e executa em paralelo nos hosts resolvidos a partir de aliases, endereços, tags ou arquivo de lista. Múltiplas tags formam uma interseção. Um host indicado individualmente também entra no lote. Use `sc -s` com as tags do lote para conferir a seleção. Ao relatar resultados, preserve as falhas por host que aparecem na saída.

## Transferência SFTP

```bash
sc cp down -j bastion-lab web-lab /var/log/app.log ./coleta/
sc cp down -r web-lab /var/log/app/ ./coleta/
sc cp up ./pacote.tar.gz /srv/entrada/ web-lab
sc cp up -l web-lab worker-lab ./pacote.tar.gz /srv/entrada/
```

Em `cp down`, a máquina local recebe os dados. O destino local omitido vem de `config.dir_cp_default`. Em `cp up`, os servidores recebem os dados. O destino remoto omitido é o diretório pessoal do usuário remoto. Em `cp up -l`, os hosts ou a lista ficam antes do arquivo local. Use `-r` para copiar um diretório inteiro. `-u` e `-j` também estão disponíveis nessas operações.

## Portas e túneis

```bash
sc port-forward -j bastion-lab db-lab 15432:5432
sc tunnel -j bastion-lab --port 5000
sc tunnel status
sc tunnel stop -j bastion-lab
```

- `port-forward` liga `127.0.0.1:15432` na máquina local a `127.0.0.1:5432` no destino SSH. A sessão permanece ativa até Ctrl+C. `--bind` muda a interface de escuta local e pode expor a porta fora do loopback.
- `tunnel` usa o jump host como destino SSH e abre um proxy SOCKS5 local autenticado. O processo roda em segundo plano por padrão. Use `-v` para manter o processo no terminal. A porta segue `--port`, `local_port_socks` do jump host e, por fim, `4000`. Usa por padrão o usuário configurado no jump host. O caminho da configuração privada para `curl --config` é exibido ao iniciar.
- `tunnel status` lista os túneis em segundo plano. `tunnel stop -j <salto>` encerra o túnel selecionado. Sem `-j`, encerra todos. O estado em `~/.sshControl/tunnels/` e os logs em `~/.sshControl/logs/tunnels/` são compartilhados entre perfis. Se o salto tiver rotas configuradas, iniciar e parar o túnel também pode adicionar e remover rotas locais.
