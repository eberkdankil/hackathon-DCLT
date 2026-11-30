# SolidaryTech — Identidade de Marca

## Essência

**Tecnologia que aproxima quem quer ajudar de quem transforma.**

A SolidaryTech conecta doadores, voluntários e ONGs. A marca equilibra dois mundos:
o **calor humano** da causa social (a "frente", o produto) e a **transparência técnica**
de uma plataforma confiável (os "bastidores", onde mostramos os microsserviços conversando).

| Atributo | Como aparece |
|---|---|
| Calorosa | Tons coral/terracota, cantos arredondados, tipografia amigável |
| Esperançosa | Verde como cor de sucesso e de "ajuda que chegou" |
| Transparente | Painel "Bastidores ao vivo": mostramos tudo que acontece, inclusive falhas |
| Confiável | Linguagem clara, sem jargão na frente; precisão técnica nos bastidores |

## Logo

Coração coral com uma pequena **rede de três nós** dentro — as conexões entre pessoas
(e entre os serviços que fazem a ajuda chegar). O nó verde, embaixo, é o destino: a ONG.

- Arquivos: `public/favicon.svg` (símbolo) e `src/brand/Logo.tsx` (símbolo + wordmark).
- Wordmark: **Solidary** em tinta + **Tech** em coral, Nunito 800.
- Área de respiro mínima: metade da altura do símbolo. Tamanho mínimo do símbolo: 20 px.
- Não distorcer, não trocar as cores dos nós, não aplicar sombra no símbolo.

## Paleta

### Frente (produto, fundo claro)

| Token | Hex | Uso |
|---|---|---|
| `--coral-500` | `#E8603C` | Cor da marca, símbolo, destaques |
| `--coral-600` | `#CC4B29` | Botões primários (contraste AA com texto branco) |
| `--coral-700` | `#A63A1E` | Links e texto de destaque |
| `--green-500` | `#2E9B74` | Sucesso, "ajuda entregue" |
| `--amber-500` | `#F0A830` | Voluntariado, avisos suaves |
| `--cream` | `#FFF9F3` | Fundo da página |
| `--sand-100` | `#F5E8D8` | Superfícies secundárias |
| `--ink-900` | `#2A211C` | Texto principal |
| `--ink-500` | `#7A6A5F` | Texto secundário |

### Bastidores (painel técnico, fundo escuro quente)

| Token | Hex | Uso |
|---|---|---|
| `--night-900` | `#1E1915` | Fundo do painel |
| `--night-800` | `#28211C` | Cartões do painel |
| `--night-text` | `#F6EEE6` | Texto |

Cada componente da arquitetura tem cor própria, usada no diagrama e nas rotas da timeline:

| Componente | Cor |
|---|---|
| ngo-service | `#3FBF8E` |
| donation-service | `#FF7A55` |
| volunteer-service | `#F5B544` |
| Gateway (nginx) | `#D8C3AA` |
| PostgreSQL | `#6FA8DC` |
| Redis | `#F06A6A` |
| SQS | `#D485B8` |
| Worker | `#FF9F7F` |
| DynamoDB | `#9B88D6` |

Estados: `ok #3FBF8E` · `aviso #F5B544` · `erro #F06A6A` · `info #8FB8E8`.

## Tipografia

- **Nunito** (variável, 400–900): títulos e texto. Arredondada, legível, acolhedora.
- **JetBrains Mono** (variável): rotas, códigos HTTP, durações e ids nos bastidores.
- Fontes empacotadas no build (`@fontsource-variable/*`): funcionam offline e sem chamadas externas.

## Voz e tom

| Na frente | Nos bastidores |
|---|---|
| Próxima, otimista, direta. "Sua doação chegou à ONG." | Precisa e didática. "Relay do outbox publicou DonationCreated no SQS (+120 ms)." |
| Fala de pessoas e causas. | Explica o *porquê* de cada salto ("por que isso importa"). |
| Nunca culpa o usuário por erros. | Mostra falhas abertamente — resiliência é parte da história. |

Português do Brasil, valores em `R$` (`Intl.NumberFormat('pt-BR')`), datas relativas ("há 2 min").

## Acessibilidade

- Texto normal com contraste mínimo AA (4.5:1) — por isso botões usam `coral-600`, não `coral-500`.
- Animações do diagrama respeitam `prefers-reduced-motion`.
- Status nunca é comunicado só por cor: sempre há ícone ou texto.
