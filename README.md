<p align="center"><img src="web/static/icon.svg" width="76" alt="Steelyard"></p>
<h1 align="center">Steelyard</h1>
<p align="center"><b>A self-hosted MaxAI alternative in Go.</b><br>Ask several language models the same thing, judge the answers without names, and keep the spending under a limit that holds.</p>

![Three answers side by side with time to first word, duration and cost](docs/screenshots/answers.jpg)

Steelyard is a model desk for teams. Connect the model services you already pay for, ask two to four models at once, and see what each answer took and cost. Your own programs use the same models through one address, each with its own key and budget. It is one Go binary with a SQLite file.

The screenshots show the demo. Its model names, prices and answers are invented.

## What it does

**Ask side by side**
- One question to two, three or four models. Answers stream next to each other
- Time to the first word, whole duration, tokens and cost for each answer. Tokens are marked as reported by the service or estimated
- Follow up with one model or with all of them, each with its own history
- Differences between two answers highlighted, plus the numbers that only one of them mentions

**Judge without names**
- Hide which model wrote what. Names, times and costs stay out of the page and out of the live stream until you have decided
- Colleagues judge shared questions for themselves
- A score table from your own judgements, with the number of cases and a range. Below ten cases it says that this is too few
- Paste answers from anywhere and judge them the same way, with no model connected
- Keep the best answers in a library together with the reason

![Two answers without names, waiting for a judgement](docs/screenshots/blind.jpg)

![Score table with ranges and a comparison of pairs](docs/screenshots/scores.jpg)

**Budgets that hold**
- Limits for the workspace, each person and each program, by day and by month, in your time zone
- A warning at a level you choose and, if you want, a hard stop
- The most a request can cost is set aside before it is sent and settled afterwards, so many requests at once cannot spend the same money
- After a crash, calls that were running are counted with the amount that was set aside

![Budgets drawn as balance beams](docs/screenshots/budgets.jpg)

**Exact costs**
- Whole numbers throughout, no floating point. Each call is rounded up once, to a billionth of a unit
- Prices have a start date and a currency. A new price never changes what was recorded before
- Reports by person, model, program and day, with an exact CSV export

![Cost report by model](docs/screenshots/report.jpg)

**One address for your programs**
- Compatible with the common chat completions form, streaming and function calls included
- One key per program, with allowed models, budget, requests per minute, last day and log
- Another model can take over, only while nothing has been sent to the program yet
- Known fields are passed on, everything else is dropped and named in a header

![A program with its models, budget and example request](docs/screenshots/program.jpg)

**Rules for sensitive text**
- Say which models may receive customer data
- A simple check looks for e-mail addresses, phone numbers, card numbers and your own words before anything is sent, and warns or stops

![Data rules](docs/screenshots/rules.jpg)

**Texts under your control**
- Delete stored texts after a time you choose, or at once
- Or log numbers only: texts then stay in memory for one hour and are never written to the database
- Private questions are closed to colleagues, managers included

## Use it from a program

Create a program under **Programs**, copy its key and use the short name of a model:

```bash
curl http://localhost:8080/api/v1/desk/chat/completions \
  -H "Authorization: Bearer $PROGRAM_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model": "small-model", "messages": [{"role": "user", "content": "Say hello."}], "max_tokens": 100}'
```

For a client library, set the base address to `http://localhost:8080/api/v1/desk`. The page `/docs` lists every field, header and error.

![Home page](docs/screenshots/home.jpg)

![Administration](docs/screenshots/admin.jpg)

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Connections, prices, budgets, rules, programs, all costs, team, API keys, activity log |
| Editor | Ask, judge, keep answers, see their own calls and costs |
| Viewer | Read shared questions, scores and the library |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/maxai-alternative-source-code.git
cd maxai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting models

Open **Models and prices** and add a connection: a name, the base address of any service with the common chat completions interface, and its key. Then add models. The page can read the list of names from the service. Enter a price for input and output per million tokens and the date from which it counts. The desk brings no prices of its own.

Keys are stored encrypted with AES-GCM and are never shown again, not even to managers. If you change the address of a connection, its key is dropped, so that nobody can send it to another server.

Without any model you can still enter prices, budgets and rules, paste answers from elsewhere, judge them without names, and fill the library and the score table.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       streaming model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- It was tested against a pretend model service that behaves well and badly. No commercial provider was tried. Services differ in which fields they accept.
- The desk speaks the common chat completions form over HTTP. Providers with another interface need a gateway in between.
- Costs are worked out from the prices you enter and the tokens the service reports. An invoice can differ, for example through cached input, discounts and taxes. Always compare it with the invoice.
- When a service reports no tokens, they are estimated from the length of the text and marked as estimated.
- The amount set aside before a call assumes the longest possible answer, so a budget can refuse a request that would have fitted in the end.
- A service that writes more than the longest answer you set, or that reports more tokens than the text can hold, can take a budget over its limit by that one call.
- The check for sensitive text knows patterns for e-mail addresses, phone and card numbers and your own words. It misses names, postal addresses and unusual spellings. It is a safety net, not a guarantee.
- Text only. Pictures, sound and files are refused.
- Questions for the desk are sent as typed, without web search or file upload.
- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

Steelyard is an independent project. It is not affiliated with, endorsed by or connected to MaxAI or its makers, and contains none of their code or artwork. The name is used only to describe what this project is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
