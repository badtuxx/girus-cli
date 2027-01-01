# Login da MESA no girus-cli

`girus mesa login` liga o Girus da máquina do aluno à conta dele na MESA. O fluxo é o de autorização de dispositivo do OAuth 2.0 (RFC 8628): a senha nunca passa pelo terminal.

## O que o aluno vê
1. `girus mesa login` mostra um código curto e o endereço exato que vai abrir, e abre a página de confirmação da MESA.
2. Na MESA, já com a sessão dele, o aluno confere o código e autoriza.
3. O terminal mostra a conta que foi ligada e pergunta se é a do aluno. Se não for, o acesso é revogado na hora e nada é enviado.
4. A partir daí, os labs concluídos entram no perfil como prática. Os que o aluno já tinha concluído naquele cluster antes do login também entram, no primeiro envio: o terminal avisa disso antes de perguntar.

Quem vê o código na tela do aluno pode confirmá-lo com a própria conta. Por isso o terminal avisa para não mostrar o código em tela compartilhada, e nada sai da máquina antes do passo 3. Sem terminal para perguntar, a conta fica ligada, mas sem envio, até o aluno rodar `girus mesa sync`.

Os comandos da conta ficam em `girus mesa`. Os nomes antigos, na raiz (`girus login`, `girus sync` e os outros), rodam o mesmo código e avisam do nome novo na saída de erro.

### Quando a MESA não informa o nome
O perfil na MESA é privado por padrão, e com o perfil privado a MESA não informa nome nem apelido. Nesse caso o terminal não inventa um nome: ele diz que não dá para identificar a conta, mostra só o nível e o XP, explica o motivo e troca a pergunta por "Foi você quem autorizou o código XXXX-XXXX na MESA agora, com a sua conta? [s/N]", em que só um "s" digitado confirma (Enter desfaz o login).

Para o nome aparecer há dois caminhos, e o terminal mostra os dois:
- o aluno autoriza a MESA a informar o nome e o XP dele ao Girus mesmo com o perfil privado. É uma autorização da conta, dada uma vez na página de confirmação do login ou na página do Girus, que vale para todas as máquinas e pode ser desfeita lá. O perfil continua privado para as outras pessoas;
- o aluno deixa o perfil público na plataforma da LINUXtips.

`girus mesa logout` revoga o token na MESA e apaga a cópia local. Funciona mesmo quando o login pelo girus está desligado na MESA. `girus mesa whoami` mostra a conta ligada e, quando o nome não vem, o motivo.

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

O mascaramento troca por `***` o que parece segredo ou dado pessoal: valores de variáveis e opções com nome de senha, token ou chave, inclusive dentro de JSON; usuário e senha em `-u` e em endereços; cabeçalhos de autorização e cookies; senhas na linha de comando de ferramentas conhecidas (inclusive `vault login`, `useradd -p`, `usermod -p` e `usuario%senha` nas ferramentas do Samba); texto entregue por pipe a um login; o que `echo` e `printf` gravam em arquivo com nome de segredo (`.env`, `senha.txt`, `/run/secrets/...`); chaves de formato conhecido; e-mails, CPF, nome no `git config` e pasta pessoal; e sequências longas com cara de chave. Ele roda três vezes: ao gravar no cluster, antes de sair da máquina e ao chegar na MESA. As três implementações passam pelos mesmos casos, em `internal/mesa/testdata/redact_vectors.json`.

É uma rede de proteção, não uma garantia. Uma senha digitada solta, sem nada em volta que a identifique, passa; nomes de host e IPs internos também. Por isso os comandos dependem de autorização própria.

## Token
- Opaco, com prefixo `mesa_girus_`, de escopo restrito: `girus:perfil` (ler o próprio perfil) e `girus:pratica` (registrar prática). Não serve para mais nada na MESA.
- Fica em `~/.girus/mesa.json`, com permissão 0600. Nunca vai para o cluster nem para o navegador.
- Só é enviado ao endereço que o emitiu, por HTTPS, e nunca segue um redirecionamento.
- Revogável pelo aluno, no terminal ou na MESA.
- Vale por 90 dias depois do último uso. Cai também quando o aluno troca a senha, pede a exclusão da conta ou revoga todos os dispositivos. Nesses casos a API responde 401 e o terminal pede um novo `girus mesa login`. Com um pedido de exclusão em andamento, a conta também não liga dispositivo novo.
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
`nick`, `name` e `profile_url` podem vir `null`, para quem não tem perfil público; nível e XP vêm sempre, porque é o próprio aluno que os vê no terminal. `profile_public` (`true` ou `false`) diz se o perfil é público, para o terminal explicar por que o nome não veio; uma MESA anterior a este campo não o envia. Opcionalmente, `next_tier` e `next_tier_xp` dizem o próximo nível e o XP que ele pede. `sharing` diz o que a conta autorizou e desde quando, como em `{"learning": true, "commands": false, "identity": false, "learning_since": "2026-12-30T13:00:00Z", "commands_since": null}`, e `settings_url` é a página onde isso muda.

`sharing.identity` é a autorização de informar o nome com o perfil privado. Com ela ligada, `name` traz o nome do perfil (ou o apelido, se o perfil não tiver nome) mesmo com `profile_public` falso; `nick` e `profile_url` continuam `null`. Ela não envia nada da máquina: só muda o que esta rota devolve. Como as outras, só o aluno a muda, na MESA. As datas mudam com o tempo: também contam o último "apagar" do aluno e o início do prazo de guarda. Sem token válido: 401.

### `POST /girus/practice`
Com o token. Pedido, com até 50 labs por chamada:
```json
{"labs": [{"name": "docker-fundamentos", "title": "Seu primeiro container em produção", "category": "docker",
           "completed_at": "2026-12-30T13:00:00Z", "duration_seconds": 840, "tasks": 5, "hints": 2}]}
```
Resposta 200: `{"accepted": 1, "rejected": 0}`. Repetir o mesmo lab e horário não duplica, e um item fora do formato é pulado sem derrubar o lote.

Quando o aluno apaga a prática na página do Girus, isso é definitivo: um lab concluído até o momento do pedido não entra de novo, mesmo reenviado por outra máquina. Esses labs contam em `rejected`. O terminal mostra quantos a MESA aceitou (`accepted`), não reenvia os recusados e, quando há recusa, diz que o que foi concluído antes de apagar não entra de novo.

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
Com o token. Resposta 204. O token deixa de valer na hora. É a única rota do terminal que responde mesmo com o login pelo girus desligado na MESA: um token que o aluno pediu para revogar não volta a valer quando o login é religado. Com o login desligado e sem um token válido, a resposta é o mesmo 404 das outras rotas.

### Limites
Quando há pedidos demais em pouco tempo, a MESA responde 429 com o cabeçalho `Retry-After`, em segundos. O terminal mostra esse tempo ("Espere 10 minutos e tente de novo"); sem o cabeçalho, pede para esperar alguns minutos.

### Conta com pedido de exclusão
Enquanto houver um pedido de exclusão da conta em andamento na MESA, a conta não liga um dispositivo novo (a troca do código responde `access_denied`) e os tokens dela respondem 401.
