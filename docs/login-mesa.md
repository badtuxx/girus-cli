# Login da MESA no girus-cli

`girus login` liga o Girus da máquina do aluno à conta dele na MESA. O fluxo é o de autorização de dispositivo do OAuth 2.0 (RFC 8628): a senha nunca passa pelo terminal.

## O que o aluno vê
1. `girus login` mostra um código curto e abre a página de confirmação da MESA.
2. Na MESA, já com a sessão dele, o aluno confere o código e autoriza.
3. O terminal mostra o perfil. A partir daí, os labs concluídos entram no perfil como prática.

`girus logout` revoga o token na MESA e apaga a cópia local. `girus whoami` mostra a conta ligada.

## O que é enviado
Nada sai da máquina antes do login. Depois dele, há três níveis, e os dois últimos começam desligados:

| Dado | Quando |
|---|---|
| Lab concluído: nome, título, tecnologia, quando terminou, duração, número de tarefas e de dicas | Sempre, depois do login |
| Como foi cada tarefa: tempo, dicas, quantos comandos, e em que tarefa um lab foi abandonado | Só se o aluno aceitar |
| Comandos digitados nos labs, com senhas e tokens mascarados | Só se o aluno aceitar, em uma pergunta separada |

As duas autorizações são dadas na MESA, na página de confirmação do login, em caixas separadas que começam desmarcadas. Elas valem para a conta, ficam registradas no servidor e mudam a qualquer momento na página do Girus. O terminal não decide nada: `girus privacy` só mostra o que vale. Gravações da sessão nunca saem da máquina.

O mascaramento troca por `***` o que parece segredo: valores de variáveis e opções com nome de senha, token ou chave, credenciais em endereços, cabeçalhos de autorização, chaves de formato conhecido, e-mails e sequências longas. É uma rede de proteção, não uma garantia, e por isso os comandos dependem de consentimento próprio.

## Token
- Opaco, com prefixo `mesa_girus_`, de escopo restrito: `girus:perfil` (ler o próprio perfil) e `girus:pratica` (registrar prática). Não serve para mais nada na MESA.
- Fica em `~/.girus/mesa.json`, com permissão 0600. Nunca vai para o cluster nem para o navegador.
- Revogável pelo aluno, no terminal ou na MESA.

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

Resposta 400, enquanto espera ou quando falha: `{"error": "authorization_pending"}`, `slow_down`, `access_denied` ou `expired_token`. O `device_code` vale uma única troca. Consultar com menos de 4 segundos de intervalo devolve `slow_down`.

### `GET /girus/me`
Com `Authorization: Bearer <token>`. Resposta 200:
```json
{"nick": "fulano", "name": "Nome público", "tier": "Pinguim-azul", "xp": 1234, "profile_url": "https://.../@fulano"}
```
`nick` e `profile_url` podem vir `null`, para quem não tem perfil público. Opcionalmente, `next_tier` e `next_tier_xp` dizem o próximo nível e o XP que ele pede. `sharing` diz o que a conta autorizou, como em `{"learning": true, "commands": false}`, e `settings_url` é a página onde isso muda. Sem token válido: 401.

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

Resposta 200: `{"accepted": 1, "rejected": 0}`. Repetir a mesma passagem não duplica nem acrescenta comandos a ela. Vão só as tarefas em que o aluno chegou, até 30 por passagem. Com a conta no teto de passagens guardadas, a resposta é 429 `insights_limit`, e o girus para de enviar sem acusar erro. Enquanto a MESA não tiver esta rota, ela responde 404 e o girus guarda os dados para depois.

### `POST /girus/device/revoke`
Com o token. Resposta 204. O token deixa de valer na hora.
