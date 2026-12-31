# Login da MESA no girus-cli

`girus mesa login` liga o Girus da máquina do aluno à conta dele na MESA. O fluxo é o de autorização de dispositivo do OAuth 2.0 (RFC 8628): a senha nunca passa pelo terminal.

## O que o aluno vê
1. `girus mesa login` mostra um código curto e o endereço exato que vai abrir, e abre a página de confirmação da MESA.
2. Na MESA, já com a sessão dele, o aluno confere o código e autoriza.
3. O terminal mostra a conta que foi ligada e pergunta se é a do aluno. Se não for, o acesso é revogado na hora e nada é enviado.
4. A partir daí, os labs concluídos entram no perfil como prática.

Quem vê o código na tela do aluno pode confirmá-lo com a própria conta. Por isso o terminal avisa para não mostrar o código em tela compartilhada, e nada sai da máquina antes do passo 3. Sem terminal para perguntar, a conta fica ligada, mas sem envio, até o aluno rodar `girus mesa sync`.

Os comandos da conta ficam em `girus mesa`. Os nomes antigos, na raiz (`girus login`, `girus sync` e os outros), rodam o mesmo código e avisam do nome novo na saída de erro.

`girus mesa logout` revoga o token na MESA e apaga a cópia local. `girus mesa whoami` mostra a conta ligada.

## O que fica na máquina
Com ou sem login, o Girus guarda no cluster do aluno as últimas 20 passagens pelos labs: tempo, dicas e comandos por tarefa. Os comandos são mascarados antes de serem gravados, e um comando digitado com um espaço na frente não é registrado. `girus mesa privacy --apagar` apaga tudo.

## O que é enviado
Nada sai da máquina antes do login. Depois dele, há três níveis, e os dois últimos começam desligados:

| Dado | Quando |
|---|---|
| Lab concluído: nome, título, tecnologia, quando terminou, duração, número de tarefas e de dicas | Sempre, depois do login |
| Como foi cada tarefa: tempo, dicas, quantos comandos, e em que tarefa um lab foi abandonado | Só se o aluno aceitar |
| Comandos digitados nos labs, com senhas e tokens mascarados | Só se o aluno aceitar, em uma pergunta separada |

Além do tempo e das dicas, "como foi cada tarefa" leva o título do lab e o nome de cada tarefa.

As duas autorizações são dadas na MESA, na página de confirmação do login, em caixas separadas que começam desmarcadas. Elas valem para a conta, ficam registradas no servidor e mudam a qualquer momento na página do Girus. Cada uma vale só para o que acontecer depois dela: uma passagem que começou antes da autorização não é enviada, mesmo que tenha terminado depois, e o servidor recusa se for.

O terminal não amplia nada, só restringe: `girus mesa privacy` mostra o que vale, e `girus mesa privacy --comandos off` faz aquele computador nunca enviar comandos, qualquer que seja a autorização da conta. Antes de cada envio pedido com `girus mesa sync`, o terminal lê a autorização atual na MESA; sem resposta, não envia. Gravações da sessão nunca saem da máquina.

Os ensaios de projeto (`girus mesa verify`) também não saem: o código vai para um pod do cluster do aluno, e o resultado fica no cluster e em `~/.girus/projetos`. Eles não dependem de login.

O mascaramento troca por `***` o que parece segredo ou dado pessoal: valores de variáveis e opções com nome de senha, token ou chave, inclusive dentro de JSON; usuário e senha em `-u` e em endereços; cabeçalhos de autorização e cookies; senhas na linha de comando de ferramentas conhecidas; texto entregue por pipe a um login; chaves de formato conhecido; e-mails, CPF, nome no `git config` e pasta pessoal; e sequências longas com cara de chave. Ele roda três vezes: ao gravar no cluster, antes de sair da máquina e ao chegar na MESA. As três implementações passam pelos mesmos casos, em `internal/mesa/testdata/redact_vectors.json`.

É uma rede de proteção, não uma garantia. Uma senha digitada solta, sem nada em volta que a identifique, passa; nomes de host e IPs internos também. Por isso os comandos dependem de autorização própria.

## Token
- Opaco, com prefixo `mesa_girus_`, de escopo restrito: `girus:perfil` (ler o próprio perfil) e `girus:pratica` (registrar prática). Não serve para mais nada na MESA.
- Fica em `~/.girus/mesa.json`, com permissão 0600. Nunca vai para o cluster nem para o navegador.
- Só é enviado ao endereço que o emitiu, por HTTPS, e nunca segue um redirecionamento.
- Revogável pelo aluno, no terminal ou na MESA.
- Vale por 90 dias depois do último uso. Cai também quando o aluno troca a senha, pede a exclusão da conta ou revoga todos os dispositivos. Nesses casos a API responde 401 e o terminal pede um novo `girus mesa login`.
- A cada login a conta recebe um e-mail com o nome do dispositivo ligado.
- Os endereços que a MESA devolve para o navegador abrir precisam ser da mesma MESA que respondeu. Com `GIRUS_MESA_URL` apontando para outro lugar, o terminal avisa que o login não usa o endereço oficial.

## API
Base: `https://api-mesa.linuxtips.io/auth`, ou o valor de `GIRUS_MESA_URL`. Corpo e resposta em JSON. As chamadas não podem levar o cabeçalho `Origin`: páginas de navegador são recusadas.

### `POST /girus/device/code`
Pedido: `{"client_id": "girus-cli", "device_name": "girus-cli 1.1.0 (darwin)"}`

Resposta 200:
```json
{
  "device_code": "segredo longo, só o CLI vê",
  "user_code": "WDJB-MJHT",
  "verification_uri": "https://.../dispositivo",
  "verification_uri_complete": "https://.../dispositivo?codigo=WDJB-MJHT",
  "expires_in": 600,
  "interval": 5
}
```

### `POST /girus/device/token`
Pedido: `{"client_id": "girus-cli", "device_code": "..."}`

Resposta 200: `{"access_token": "mesa_girus_...", "token_type": "Bearer", "scope": "girus:perfil girus:pratica"}`

`POST /girus/device/code` pode responder 429 `slow_down`, com `Retry-After`, quando há pedidos demais em aberto.

Resposta 400, enquanto espera ou quando falha: `{"error": "authorization_pending"}`, `slow_down`, `access_denied` ou `expired_token`. O `device_code` vale uma única troca. Consultar com menos de 4 segundos de intervalo devolve `slow_down`.

### `GET /girus/me`
Com `Authorization: Bearer <token>`. Resposta 200:
```json
{"nick": "fulano", "name": "Nome público", "tier": "Pinguim-azul", "xp": 1234, "profile_url": "https://.../@fulano"}
```
`nick`, `name` e `profile_url` podem vir `null`, para quem não tem perfil público; nível e XP vêm sempre, porque é o próprio aluno que os vê no terminal. Opcionalmente, `next_tier` e `next_tier_xp` dizem o próximo nível e o XP que ele pede. `sharing` diz o que a conta autorizou e desde quando, como em `{"learning": true, "commands": false, "learning_since": "2026-12-30T13:00:00Z", "commands_since": null}`, e `settings_url` é a página onde isso muda. As datas mudam com o tempo: também contam o último "apagar" do aluno e o início do prazo de guarda. Sem token válido: 401.

### `POST /girus/practice`
Com o token. Pedido, com até 50 labs por chamada:
```json
{"labs": [{"name": "docker-fundamentos", "title": "Seu primeiro container em produção", "category": "docker",
           "completed_at": "2026-12-30T13:00:00Z", "duration_seconds": 840, "tasks": 5, "hints": 2}]}
```
Resposta 200: `{"accepted": 1, "rejected": 0}`. Repetir o mesmo lab e horário não duplica, e um item fora do formato é pulado sem derrubar o lote.

Como o lab roda em uma máquina que o aluno controla, a MESA trata esse registro como prática declarada, sem valor de prova.

### `POST /girus/insights`
Com o token. Até 10 passagens por chamada:
```json
{"attempts": [{"name": "docker-fundamentos", "title": "Seu primeiro container em produção", "category": "docker", "ended_at": "2026-12-30T13:00:00Z",
               "duration_seconds": 840, "finished": false,
               "tasks": [{"name": "Rode o primeiro container", "seconds": 95, "hints": 1, "commands": 4, "done": true}],
               "commands": [{"task": 0, "text": "docker run --name ola alpine:3.22 echo oi"}]}]}
```
Quem decide o que entra é a autorização gravada na conta, não o pedido:
- sem a autorização de aprendizado, a resposta é 403 `sharing_off` e nada é gravado;
- sem a autorização de comandos, o campo `commands` é descartado;
- com ela, o servidor mascara os comandos de novo antes de gravar, com as mesmas regras do cliente.

Resposta 200: `{"accepted": 1, "rejected": 0}`. Repetir a mesma passagem não duplica nem acrescenta comandos a ela. Vão só as tarefas em que o aluno chegou, até 30 por passagem. O teto por conta é de 500 passagens ou 5 MB; nele, a resposta é 429 `insights_limit`, e o girus para de enviar sem acusar erro. `rejected` conta também as passagens recusadas por terem começado antes da autorização. Enquanto a MESA não tiver esta rota, ela responde 404 e o girus guarda os dados para depois.

### `POST /girus/device/revoke`
Com o token. Resposta 204. O token deixa de valer na hora.
