# probed

**[English](README.md)** · Русский

**probed** — утилита для проверки Linux-серверов (VPS и выделенных) и **dual-stack IP Region (IPv4 + IPv6)** в одном статическом Go-бинарнике. Без установки `fio`, `sysbench`, `jq`, `curl` или `speedtest-cli`.

Сайт: **[probed.noyevy.com](https://probed.noyevy.com)**

```sh
curl -sL probed.noyevy.com | sh          # быстрый тест сервера + IP (~30 с)
curl -sL ip.probed.noyevy.com | sh       # полный dual-stack IP Region + репутация (~8 с)
curl -sL full.probed.noyevy.com | sh     # глубокий тест сервера + полный IP Region (~3–5 мин)
curl -sL long.probed.noyevy.com | sh     # full + 2 ч мониторинга CPU/smokeping
```

Также доступен алиас `region.probed.noyevy.com` (= `ip.probed.noyevy.com`) и запуск через `wget -qO-`.

Скрипт скачивает релизный бинарник под вашу архитектуру (`linux`/`darwin`, `amd64`/`arm64`), сверяет его с `SHA256SUMS`, запускает из временной папки и удаляет после завершения. Аргументы пробрасываются напрямую:

```sh
# IP Region через SOCKS5 или HTTP прокси (учётные данные в отчёты не попадают)
curl -sL ip.probed.noyevy.com | sh -s -- --proxy socks5://127.0.0.1:1080

# Только IPv4 или только IPv6, без маскирования IP
curl -sL ip.probed.noyevy.com | sh -s -- -4 --show-ip

# Только сеть и IP с сохранением отчёта в JSON и Markdown
curl -sL probed.noyevy.com | sh -s -- --only net,ip --json result.json --md report.md

# Мониторинг 30 минут вместо 2 часов
curl -sL long.probed.noyevy.com | sh -s -- --duration 30m

# Установить бинарник в /usr/local/bin (или ~/.local/bin)
curl -sL probed.noyevy.com | sh -s -- --install

# Зафиксировать конкретную версию
PROBED_VERSION=v1.1.6 sh -c 'curl -sL probed.noyevy.com | sh'
```

## Пример вывода

![probed server benchmark and dual-stack IP Region](docs/preview.png)

## Что измеряется

| Секция | `--quick` | `--ip` / `--region` | `--full` |
|---|---|---|---|
| **system** | CPU, ядра/потоки, частоты, RAM/swap, виртуализация (KVM, LXC, OpenVZ, Xen, VMware, bare metal), ядро, ОС, TCP CC + qdisc, IPv4/IPv6 | то же | то же |
| **cpu** | детерминированные ядра на чистом Go (`sha256`, `AES-GCM`, решето простых) в 1 и N потоков, **`steal%`** из `/proc/stat`, частоты по ядрам, учёт SMT на bare metal | — | + 75 с sustained-нагрузки (проверка троттлинга после бёрста) |
| **mem** | пропускная способность read/write/copy (1..N привязанных потоков), задержки L1/L2/L3/RAM, проверка оверселла RAM (25% RAM, balloon/KSM) | — | буфер 1 GiB, задержка под нагрузкой (0–100%), random 64B MLP 1/4/16, матрица NUMA, тест оверселла до 75% RAM |
| **disk** | 1 GiB файл, `io_uring` QD16/QD8 (авто-откат на sync-потоки), `O_DIRECT` (откат на `O_DSYNC`), seq 1M, 4K rand QD1/QD16 (IOPS, p50/p95/p99) | — | файл больше RAM, кривая записи burst → sustained (cache cliff) |
| **net** | TCP RTT/jitter/loss до 18 зеркал, download/upload (адаптивные чанки для 100M–10G) и **bufferbloat** под нагрузкой | — | все доступные зеркала в обе стороны, больше потоков |
| **ip & region** | 8 баз GeoIP, ключевые платформы/AI/CDN, 12 DNSBL, Kinetio DTIH | **Полный dual-stack IPv4 + IPv6**: 11 баз GeoIP, 16 платформ, 12 AI API, 6 проверок доступности, 3 CDN PoP, 24 DNSBL, DTIH, Attention и покрытие `Coverage` | то же + все сервисы |
| **dpi** | авто для RU IP (или `--dpi`): SNI-фильтрация, заморозка TCP на 16 КБ, MTProto | авто для RU IP (или `--dpi`) | то же, больше целей |
| **long** | — | — | с `--long` / `--duration`: сэмплы CPU/steal каждые 30 с + 1 Hz TCP smokeping со спайками и потерями |

Тестовый файл диска удаляется всегда — при нормальном завершении, ошибке и по `Ctrl-C`/`SIGTERM`. Первый `Ctrl-C` останавливает текущий этап и выводит уже собранные результаты.

### Какие сервисы проверяет IP Region

- **GeoIP (11 баз)**: `ipinfo.io`, `ip-api.com`, `ipwho.is`, `ipquery.io`, `MaxMind (ifconfig.co)`, `Cloudflare`, `ip2location.io`, `geojs.io`, `country.is`, `RIPE RDAP`, `ipapi.is`
- **Платформы (16)**: Google, YouTube, ChatGPT, Claude, Netflix (`fast.com` + проверка licensed title), Spotify, Reddit, Twitch, Disney+, TikTok, Apple, Steam, Microsoft, Ookla, JetBrains, PlayStation
- **AI сервисы и API (12)**: Gemini, OpenAI API, Anthropic API, Grok API, DeepSeek API, Qwen Intl, Qwen CN, Kimi Intl, Kimi CN, GLM Intl, MiniMax Intl, SiliconFlow
- **Доступность (6)**: Google Search (капча `/sorry/`), YouTube Premium, Spotify Signup, Disney+ Access, Reddit Guest, Instagram
- **CDN / Edge PoP (3)**: Cloudflare PoP (IATA), YouTube CDN (GGC edge + IATA), Netflix CDN (OCA edge + IATA)

При массовых таймаутах утилита не рисует фиктивные `100/100`: оценивается доля ответивших проверок (`Coverage`), при недостатке данных ставится `?` (`N/A`), а при частичном покрытии потолок оценки ограничен `C`.

## Флаги

```
--quick | -q                  быстрый тест сервера + базовый IP (по умолчанию)
--ip | --region | -i          полный dual-stack IP Region + репутация IP
--full | -f                   глубокий тест сервера + полный IP Region
--long | -l                   full + мониторинг (по умолчанию 2h)
--duration 30m                длительность --long (implies --long)
--only cpu,mem,disk,net,ip    выбрать конкретные секции
-4, --ipv4                    проверять только IPv4 в секции IP Region
-6, --ipv6                    проверять только IPv6 в секции IP Region
-p, --proxy URL               прокси для IP Region (http://, https://, socks5://)
--json [FILE|-]               отчёт в JSON (schema_version 2)
--md [FILE|-]                 отчёт в Markdown
--plain                       простой текст без рамок/цветов (авто при пайпе)
--color auto|always|never     управление цветами (учитывает NO_COLOR=1)
--theme auto|dark|light       тема оформления (или PROBED_THEME)
--render FILE                 перерендерить сохранённый JSON-отчёт
--dir PATH                    папка для дискового теста (не tmpfs)
--mem-max-pct N               тест оверселла RAM: максимум N% свободной памяти (25/75; 0 = выкл)
--dpi / --no-dpi              принудительно включить / выключить DPI-проверку
--show-ip / --hide-ip         показать полный IP или маскировать до /24 и /48 (по умолчанию)
-v, --verbose                 подробная расшифровка оценок и частот по ядрам
--version                     версия утилиты
```

## Сборка из исходников

Требуется Go 1.24+, `CGO_ENABLED=0`.

```sh
make build        # сборка ./probed под текущую ОС
make test vet     # юнит-тесты и кросс-платформенный go vet
make sums         # dist/probed-{linux,darwin}-{amd64,arm64} + dist/SHA256SUMS
make site         # генерация site/{run,ip,region,full,long}.sh из run.sh
```

При пуше тега `v*` (например, `git tag v1.1.6 && git push --tags`) GitHub Actions автоматически собирает статические бинарники под Linux и macOS (`amd64`/`arm64`), считает `SHA256SUMS` и публикует GitHub Release.

## Деплой поддоменов (Nginx)

Пример конфигурации для раздачи скриптов CLI-клиентам (`curl`/`wget`) и `site/index.html` браузерам лежит в [`deploy/nginx.conf`](deploy/nginx.conf):

```sh
sudo mkdir -p /var/www/probed
sudo cp site/* /var/www/probed/
sudo cp deploy/nginx.conf /etc/nginx/sites-available/probed.noyevy.com.conf
sudo ln -s /etc/nginx/sites-available/probed.noyevy.com.conf /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

## Благодарности и лицензия

Основано на идеях и открытом коде [PalMeany/tested-cli](https://github.com/PalMeany/tested-cli), [vernette/ipregion](https://github.com/vernette/ipregion) и [Davoyan/ipregion](https://github.com/Davoyan/ipregion) (`ipregion.xyz`).

Распространяется под лицензией [MIT](LICENSE).
