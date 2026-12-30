# Login da MESA no girus-cli

`girus login` liga o Girus da máquina do aluno à conta dele na MESA. O fluxo é o de autorização de dispositivo do OAuth 2.0 (RFC 8628): a senha nunca passa pelo terminal.

## O que o aluno vê
1. `girus login` mostra um código curto e abre a página de confirmação da MESA.
2. Na MESA, já com a sessão dele, o aluno confere o código e autoriza.
3. O terminal mostra o perfil. A partir daí, os labs concluídos entram no perfil como prática.

`girus logout` revoga o token na MESA e apaga a cópia local. `girus whoami` mostra a conta ligada.

## O que é enviado
Só depois do login, e só isto: nome do lab, título, tecnologia, quando terminou, duração, número de tarefas e de dicas usadas. Comandos digitados e gravações da sessão não saem da máquina.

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
`nick` e `profile_url` podem vir `null`, para quem não tem perfil público. Sem token válido: 401.

### `POST /girus/practice`
Com o token. Pedido, com até 50 labs por chamada:
```json
{"labs": [{"name": "docker-fundamentos", "title": "Seu primeiro container em produção", "category": "docker",
           "completed_at": "2026-12-30T13:00:00Z", "duration_seconds": 840, "tasks": 5, "hints": 2}]}
```
Resposta 200: `{"accepted": 1, "rejected": 0}`. Repetir o mesmo lab e horário não duplica, e um item fora do formato é pulado sem derrubar o lote.

Como o lab roda em uma máquina que o aluno controla, a MESA trata esse registro como prática declarada, sem valor de prova.

### `POST /girus/device/revoke`
Com o token. Resposta 204. O token deixa de valer na hora.
