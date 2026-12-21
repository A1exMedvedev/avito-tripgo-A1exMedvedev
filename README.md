# TripGo — Trip Service

Сервис поездок учебного проекта TripGo (курс «Разработка микросервисов на Go»).
Задания и контракты — в [`course-go-autumn-2026/course`](https://github.com/course-go-autumn-2026/course).

Сейчас сделаны:

- **лабораторная работа 1**: HTTP API по OpenAPI-контракту, PostgreSQL, миграции и
  менеджер транзакций, плюс оба задания со звёздочкой: идемпотентность по
  `Idempotency-Key` и многостадийный `Dockerfile`;
- **лабораторная работа 2**: код разложен по слоям, есть тесты, линтер, логи, метрики
  и трейсы. Снаружи сервис ведёт себя так же, новых ручек и миграций нет;
- **лабораторная работа 3**: координаты и маршрут поездки, фоновый опрос поездок без
  свежих координат через сканер, ограниченную очередь, пул воркеров и Push Service;
- **лабораторная работа 4**: gRPC-сервер рядом с HTTP над теми же usecase, гейтвей
  Push Service переведён на gRPC, событие `trip.completed` в Kafka, создание поездок по
  командам из Kafka с идемпотентностью по `command_id` и DLQ;
- **лабораторная работа 5**: ретраи с backoff, rate limiter и circuit breaker на вызовах
  Push Service, ретраи публикации в Kafka, transactional outbox для `trip.completed`
  (вариант А).

## Требования

- Go 1.27+ (версия из `go.mod`; код использует `errors.AsType` и `new(expr)` из Go 1.26)
- [`tripgoctl`](https://github.com/course-go-autumn-2026/course-infra) и Docker для
  локального окружения
- `protoc` для `make generate` (`brew install protobuf`)
- `oapi-codegen`, `goose`, `mockgen`, `protoc-gen-go` и `protoc-gen-go-grpc` ставить
  отдельно не нужно: они подключены в `go.mod` как `tool` и запускаются через `go tool`.
  `make generate` передаёт `protoc` путь к плагинам из `go tool -n`, поэтому версии
  плагинов закреплены в `go.mod`
- `golangci-lint` тоже: `make lint` запускает закреплённую версию через `go run`
- Docker для `make test-integration`

## Запуск

```bash
tripgoctl cluster start        # один раз
tripgoctl environment start    # PostgreSQL, коллектор, Push Service и Redpanda, адреса в .env
make migrate                   # накатить миграции
make run                       # HTTP на $HTTP_ADDR (:8080), gRPC на $GRPC_ADDR (:9091)
```

`Makefile` сам подхватывает переменные из `.env`. Другой файл можно передать через
`make run ENV_FILE=...`.

| Цель | Что делает |
|---|---|
| `make generate` | генерирует `api/api.gen.go` из OpenAPI, `internal/generated/{trip,push}/v1` из proto и моки через `go generate` |
| `make migrate` | накатывает все миграции |
| `make migrate-down` | откатывает последнюю миграцию |
| `make migrate-reset` | откатывает все миграции |
| `make migrate-status` | показывает статус миграций |
| `make run` | запускает сервис |
| `make build` | собирает бинарь в `bin/trip-service` |
| `make test` | все unit-тесты с `-race`, печатает итоговое покрытие `internal/domain` и `internal/usecase` |
| `make test-integration` | интеграционные тесты на настоящих PostgreSQL и Redpanda (`testcontainers-go`, нужен Docker) |
| `make lint` | `golangci-lint` с конфигом курса |
| `make fmt` | форматтеры `gofumpt` и `gci` |
| `make docker-build` | собирает образ `trip-service:local` из `deploy/Dockerfile` |
| `make docker-run` | запускает образ рядом с PostgreSQL из `tripgoctl` (сеть хоста, переменные из `.env`) |

## Переменные окружения

Конфиг читает библиотека [`caarlos0/env`](https://github.com/caarlos0/env): имя переменной,
обязательность и значение по умолчанию записаны в тегах структуры `internal/config.Config`.
Ограничения на значения (положительные таймауты, `DATABASE_MIN_CONNS <= DATABASE_MAX_CONNS`,
допустимый протокол) проверяет `go-playground/validator` по тегам `validate`. Если
переменной нет или значение неверное, сервис не запускается и перечисляет все ошибки
сразу. Пример — [`.env.example`](.env.example).

| Переменная | Обязательна | Пример | Что задаёт |
|---|---|---|---|
| `HTTP_ADDR` | да | `:8080` | адрес HTTP-сервера |
| `LOG_LEVEL` | да | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | да | `10s` | общий бюджет на graceful shutdown |
| `DATABASE_URL` | да | `postgres://…` | строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS` | да | `10` | максимум соединений в пуле |
| `DATABASE_MIN_CONNS` | да | `2` | минимум соединений в пуле |
| `DATABASE_MAX_CONN_LIFETIME` | да | `30m` | время жизни соединения |
| `DATABASE_CONNECT_TIMEOUT` | да | `5s` | таймаут подключения и стартового `Ping` |
| `DATABASE_QUERY_TIMEOUT` | да | `3s` | таймаут одного запроса к базе и проверки `/ready` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | да | `http://localhost:4318` | адрес коллектора телеметрии |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | нет | `http/protobuf` | поддержан только `http/protobuf`, с другим значением сервис не стартует |
| `OTEL_SERVICE_NAME` | нет | `trip-service` | `service.name` и поле `service` в логах |
| `OTEL_RESOURCE_ATTRIBUTES` | нет | `service.namespace=tripgo,deployment.environment=local` | атрибуты ресурса, читает SDK |
| `OTEL_TRACES_SAMPLER` | нет | `parentbased_always_on` | сэмплирование, читает SDK |
| `OTEL_METRIC_EXPORT_INTERVAL` | нет | `60000` | период отправки метрик в мс, читает SDK |
| `HTTP_READ_TIMEOUT` | нет | `10s` | `http.Server.ReadTimeout` |
| `HTTP_READ_HEADER_TIMEOUT` | нет | `5s` | `http.Server.ReadHeaderTimeout` |
| `HTTP_WRITE_TIMEOUT` | нет | `15s` | `http.Server.WriteTimeout` |
| `HTTP_IDLE_TIMEOUT` | нет | `60s` | `http.Server.IdleTimeout` |
| `IDEMPOTENCY_KEY_TTL` | нет | `24h` | сколько живёт ключ `Idempotency-Key` |
| `POSITION_CHECK_INTERVAL` | нет | `30s` | период тикера сканера и пауза между повторными пушами |
| `POSITION_STALE_AFTER` | нет | `60s` | сколько поездка может молчать, прежде чем её опросить |
| `POSITION_WORKERS` | нет | `4` | число воркеров |
| `POSITION_QUEUE_SIZE` | нет | `100` | ёмкость очереди |
| `PUSH_GRPC_ADDR` | да | `localhost:9095` | gRPC-адрес Push Service, пишет `tripgoctl` в `.env` |
| `PUSH_REQUEST_TIMEOUT` | нет | `1s` | таймаут одной попытки вызова Push Service |
| `PUSH_TASK_TIMEOUT` | нет | `2s` | бюджет задачи: все попытки, паузы и ожидание лимитера |
| `PUSH_RETRY_MAX_ATTEMPTS` | нет | `3` | сколько всего попыток, считая первую |
| `PUSH_BACKOFF_INITIAL` | нет | `100ms` | пауза перед первым повтором |
| `PUSH_BACKOFF_MAX` | нет | `2s` | потолок паузы |
| `PUSH_BACKOFF_MULTIPLIER` | нет | `2.0` | во сколько раз растёт пауза |
| `PUSH_BACKOFF_JITTER` | нет | `0.2` | какую долю паузы можно случайно вычесть, от 0 до 1 |
| `PUSH_RATE_LIMIT_RPS` | нет | `20` | сколько вызовов в секунду разрешает лимитер |
| `PUSH_RATE_LIMIT_BURST` | нет | `40` | сколько вызовов проходит сразу после простоя |
| `PUSH_BREAKER_FAILURES` | нет | `10` | сколько ошибок подряд открывают circuit breaker |
| `PUSH_BREAKER_OPEN_TIMEOUT` | нет | `10s` | пауза до пробных вызовов |
| `PUSH_BREAKER_SUCCESSES` | нет | `2` | сколько успешных проб закрывают circuit breaker |
| `GRPC_ADDR` | да | `:9091` | адрес gRPC-сервера |
| `BROKER_BROKERS` | да | `localhost:19092` | адреса брокеров через запятую, пишет `tripgoctl` в `.env` |
| `BROKER_REQUEST_TIMEOUT` | нет | `2s` | таймаут одной попытки публикации и коммита оффсета |
| `BROKER_PUBLISH_TIMEOUT` | нет | `7s` | бюджет публикации в DLQ вместе с повторами |
| `BROKER_RETRY_MAX_ATTEMPTS`, `BROKER_BACKOFF_{INITIAL,MAX,MULTIPLIER,JITTER}` | нет | `3`, `100ms`, `2s`, `2.0`, `0.2` | то же, что `PUSH_*`, для Kafka; по этому же backoff откладываются события outbox |
| `OUTBOX_POLL_INTERVAL` | нет | `1s` | как часто publisher проверяет outbox |
| `OUTBOX_BATCH_SIZE` | нет | `100` | сколько событий берётся за раз |
| `TRIP_EVENTS_TOPIC` | нет | `trip.events.v1` | топик событий о завершении |
| `TRIP_COMMANDS_TOPIC` | нет | `trip.commands.v1` | топик команд на создание поездки |
| `TRIP_COMMANDS_DLQ_TOPIC` | нет | `trip.commands.v1.dlq` | DLQ для команд |
| `CONSUMER_GROUP` | нет | `trip-service` | consumer-группа |

У необязательных переменных есть значения по умолчанию, и сервис запускается с `.env`,
который сгенерировал `tripgoctl`.

## API

Источник истины — [`contracts/openapi/trip-service.openapi.yaml`](contracts/openapi/trip-service.openapi.yaml).

| Метод | Путь | Ответы |
|---|---|---|
| `POST` | `/api/v1/trips` | `201` + `Location`, `200` на повтор с тем же `Idempotency-Key`, `400`, `409 driver_busy` / `idempotency_conflict`, `500` |
| `GET` | `/api/v1/trips/{tripId}` | `200`, `400`, `404`, `500` |
| `POST` | `/api/v1/trips/{tripId}/finish` | `200`, `400`, `404`, `409 trip_completed`, `500` |
| `GET` | `/health` | `200` |
| `GET` | `/ready` | `200`, `503` |
| `POST` | `/api/v1/trips/{tripId}/positions` | `201`, `400` (координаты вне диапазона, `recorded_at` не разобрался или больше чем на минуту в будущем), `404`, `409 trip_completed`, `500` |
| `GET` | `/api/v1/trips/{tripId}/positions` | `200` (точки по `recorded_at`, затем по `id`), `400`, `404`, `500` |

Ошибки отдаются по RFC 9457 в `application/problem+json` с полем `code`. Текст
ошибок базы и SQL в ответ не попадает, только в лог.

```bash
curl -si -X POST localhost:8080/api/v1/trips \
  -H 'content-type: application/json' \
  -d '{"user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c",
       "driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5",
       "start_point":{"latitude":59.9398,"longitude":30.3146},
       "end_point":{"latitude":59.9290,"longitude":30.3626},
       "price":1450}'
```

## Архитектура

Зависимости направлены внутрь: транспорт и репозитории знают про usecase и домен,
usecase знает про домен, домен не знает ни про кого. Правила проверяет `depguard`
из `.golangci.yml`, поэтому нарушение ломает `make lint`.

```
cmd/trip-service ──► internal/config
        │
        ▼
internal/container          единственное место, где создаются реализации
   │         │        │
   ▼         ▼        ▼
http/*   usecase/*   repository/*  ──► infra/postgres
   │         │             │           infra/telemetry
   │         ▼             │
   └──► domain, model ◄────┘
```

| Пакет | Что внутри | Что знает |
|---|---|---|
| `cmd/trip-service` | читает конфиг, зовёт `container.New`, ждёт сигнала | `config`, `container` |
| `internal/config` | разбор и проверка переменных окружения | ничего |
| `internal/container` | создаёт реализации и связывает их | все пакеты |
| `internal/domain/trip` | поездка, статусы и переход `Finish`, правила валидации в тегах, ошибки | `validator` |
| `internal/model` | структуры, которые ходят между слоями | домен |
| `internal/usecase/trip/{create,get,finish}` | сценарии: транзакции, бизнес-логи, бизнес-метрики | домен, `model` |
| `internal/service/idempotency` | занятие ключа идемпотентности, срок жизни ключа, сравнение отпечатков | домен, `model` |
| `internal/usecase/position/{save,list}` | сохранение координаты и маршрут | домен, `model` |
| `internal/http/position/{save,list}` | ручки координат | домен, `model`, `api` |
| `internal/repository/position` | SQL для `trip_positions` | домен, `infra/postgres/transaction` |
| `internal/worker/positions` | сканер, очередь, пул воркеров | `model`, OTel |
| `internal/gateway/push` | gRPC-клиент Push Service | OTel, gRPC, `generated/push` |
| `internal/grpc/trip/{create,get,finish}`, `internal/grpc/position/{save,list}` | gRPC-методы: разбор запроса и ответ, по пакету на метод | домен, `model`, `generated/trip` |
| `internal/grpc/server` | gRPC-сервер, interceptor'ы, health и reflection | `grpc/*` |
| `internal/grpc/interceptor` | `Logging → Metrics → Recover`, трейсы — stats handler `otelgrpc` | OTel, gRPC |
| `internal/grpc/domainerror` | единственный маппинг ошибки в gRPC-код | домен, gRPC |
| `internal/grpc/request`, `internal/grpc/response` | конвертация proto ↔ домен | домен, `generated/trip` |
| `internal/worker/outbox` | публикация событий из outbox в фоне | `model`, OTel |
| `internal/producer/tripevents` | событие `trip.completed`: `Recorder` пишет тело в outbox, `Publisher` отправляет в топик с ключом и заголовками | домен, `model` |
| `internal/repository/outbox` | SQL для `outbox_events` | `model`, `infra/postgres/transaction` |
| `internal/infra/retry` | backoff и повторы, общие для Push Service и Kafka | OTel |
| `internal/infra/ratelimit` | token bucket | OTel |
| `internal/infra/breaker` | circuit breaker | OTel |
| `internal/consumer/tripcommands` | разбор команды, вызов usecase, DLQ | домен, `model` |
| `internal/infra/kafka` | клиент franz-go: продюсер и consumer-группа | franz-go, OTel, `model` |
| `internal/generated` | код, сгенерированный из proto | protobuf, gRPC |
| `internal/infra/clock` | настоящий тикер за интерфейсом сканера | ничего |
| `internal/http/trip/{create,get,finish}` | разбор запроса и ответ, по пакету на ручку | домен, `model`, `api` |
| `internal/http/health` | `/health` и `/ready` | `api` |
| `internal/http/domainerror` | единственный маппинг ошибки в `Problem` | домен, `api` |
| `internal/http/middleware` | `Recover → Tracing → Logging → Metrics` | OTel, chi |
| `internal/http/router` | роутер, валидация по OpenAPI, порядок middleware | `api`, `http/*` |
| `internal/http/response` | запись JSON и `problem+json`, поездка в DTO | домен, `api` |
| `internal/repository/trip` | SQL | домен, `model`, `infra/postgres/transaction` |
| `internal/infra/postgres` | пул pgx и трейсер запросов | `config`, OTel |
| `internal/infra/postgres/transaction` | менеджер транзакций | pgx |
| `internal/infra/telemetry` | провайдеры OTel, логгер, бизнес-метрики | `config`, OTel |

### Где объявлены интерфейсы и почему там

Интерфейс лежит в `contract.go` того пакета, который его использует, и не
экспортируется. Usecase формулирует, что ему нужно, а реализаций может быть несколько.
Поэтому интерфейсы узкие: `usecase/trip/get` просит только `Fetch`, хотя `repository/trip.Repo`
умеет больше. Моки генерирует `mockgen` в `mocks_test.go` рядом с кодом.

Логгер тоже зависимость за интерфейсом: каждый потребитель объявляет только нужные ему
методы (`InfoContext` у usecase, `ErrorContext` у хендлеров, `WarnContext` у `/ready`,
`LogAttrs` у middleware). `*slog.Logger` им подходит, но его можно заменить, не трогая
потребителей, а в тестах подставить мок и проверить, что событие действительно записано.

Логика идемпотентности вынесена из usecase создания в `internal/service/idempotency`.
Usecase только решает, когда занимать ключ, и считает отпечаток параметров поездки, а
сервис отвечает за срок жизни ключа и за сравнение отпечатков. Так её можно
переиспользовать для других ручек и тестировать отдельно.

Второй транспорт в ЛР4: `internal/grpc/...` объявляет
свои интерфейсы на те же usecase, у него свой маппинг ошибок в gRPC-коды, а `container`
отдаёт один и тот же экземпляр usecase и HTTP-ручке, и gRPC-методу, и консьюмеру.

### Отступления от раскладки задания

- `cmd/trip-service`, а не `cmd/service`: так записано в разделе 8 `conventions.md`.
- OpenAPI-код лежит в `api/`, а не в `internal/generated/`: так записано в `conventions.md`,
  и на `api/` рассчитаны исключения в конфиге линтера курса. Код из proto лежит в
  `internal/generated/`, как в задании ЛР4.
- gRPC-методы координат лежат в `internal/grpc/position/{save,list}`, а не в
  `internal/grpc/trip/`: имена пакетов совпадают на всех слоях (`usecase/position/save` →
  `http/position/save` → `grpc/position/save`).
- `internal/producer/tripevents`: в раскладке нет места для продюсера событий. Это не
  клиент брокера (он в `infra/kafka`) и не поход в соседний сервис, а формирование нашего
  события, поэтому пакет назван симметрично `consumer/<топик>`.
- Добавлены `http/router`, `http/response` и `http/health`. Роутеру и общей записи ответа
  нет места в пакете одной ручки, а `/health` и `/ready` не относятся к поездкам.
- `convert.go` есть только у `http/trip/create`. Перевод поездки в ответ один на три ручки,
  он лежит в `http/response/trip.go`, чтобы не копировать его трижды.
- Добавлен `internal/service/idempotency`: это общая логика, а не сценарий одной ручки.
- Правила пакета на действие и инфраструктуры отдельно от бизнес-логики соблюдены.

## Тесты

| Что | Где | Чем |
|---|---|---|
| Домен: `Finish`, валидация | `internal/domain/trip` | table-driven, без моков |
| Usecase | `internal/usecase/trip/*` | `gomock` на репозиторий, `txManager`, метрики, логгер |
| Сервис идемпотентности | `internal/service/idempotency` | `gomock` на репозиторий |
| Маппинг ошибок | `internal/http/domainerror` | table-driven |
| Хендлеры | `internal/http/trip/*`, `internal/http/health` | `httptest` + моки usecase и логгера |
| Репозиторий, транзакции, выборка для опроса, координаты | `internal/repository/trip` | настоящий PostgreSQL, тег `integration` |
| Сканер, очередь, воркеры | `internal/worker/positions` | `gomock`, управляемый тикер, in-memory метрики, `goleak` |
| Гейтвей Push Service | `internal/gateway/push` | настоящий gRPC-сервер-заглушка на `127.0.0.1:0`, моки ретрая, лимитера и брейкера, `goleak` |
| Backoff, лимитер, circuit breaker | `internal/infra/{retry,ratelimit,breaker}` | время подменяет `testing/synctest`, in-memory метрики, `goleak` |
| Publisher outbox | `internal/worker/outbox` | `gomock`, управляемый тикер, in-memory метрики, `goleak` |
| Outbox целиком | `internal/repository/outbox` | настоящие Redpanda и PostgreSQL, тег `integration` |
| gRPC-методы | `internal/grpc/trip/*`, `internal/grpc/position/*` | моки usecase и логгера, проверка кода и тела ответа |
| Маппинг ошибок gRPC, конвертация proto ↔ домен | `internal/grpc/domainerror`, `internal/grpc/request`, `internal/grpc/response` | table-driven |
| События | `internal/producer/tripevents` | моки outbox и продюсера, проверка тела, ключа и заголовков |
| Обработчик команд | `internal/consumer/tripcommands` | моки usecase, DLQ, метрик и логгера |
| Команда из топика → поездка в БД | `internal/consumer/tripcommands` | настоящие Redpanda и PostgreSQL, тег `integration` |

Unit-тесты написаны в одном стиле: один табличный тест на функцию, у каждого сценария
своя функция `setup`, которая задаёт поведение моков, ожидаемый результат и
`wantErr assert.ErrorAssertionFunc`. Контроллер gomock создаётся заново на каждый сценарий,
поэтому неожиданный вызов мока, например лишняя запись в лог, роняет тест.

Где искать обязательные сценарии (подтест — имя сценария в таблице):

| Сценарий | Тест |
|---|---|
| создание — успех | `usecase/trip/create: TestUsecase_Do/успех без ключа идемпотентности`, `http/trip/create: TestHandler_Handle/успех, поездка создана` |
| занятый водитель → `409` | `usecase/trip/create: TestUsecase_Do/ошибка, водитель занят`, `http/trip/create: TestHandler_Handle/водитель занят → 409`, `repository/trip: TestSave_DriverBusy` |
| завершение активной — успех | `usecase/trip/finish: TestUsecase_Do/успех, активная поездка завершена`, `http/trip/finish: TestHandler_Handle/успех` |
| завершение завершённой → `409` | `domain/trip: TestTrip_Finish`, `usecase/trip/finish: TestUsecase_Do/ошибка, поездка уже завершена…`, `http/trip/finish: TestHandler_Handle/поездка уже завершена → 409` |
| несуществующая → `404` | `usecase/trip/get: TestUsecase_Do/ошибка, поездка не найдена`, `http/trip/get: TestHandler_Handle/поездка не найдена → 404` |
| невалидное тело → `400 invalid_request` | `http/trip/create: TestHandler_Handle/невалидный JSON → 400` и соседние сценарии |
| ошибка репозитория → `500` без деталей | `http/trip/*: TestHandler_Handle/ошибка репозитория → 500 без деталей…`, `http/domainerror: TestWrite` |
| откат `INSERT` в двух таблицах | `repository/trip: TestTransaction_RollbackRevertsBothTables` |

Сценарии лабораторной работы 3:

| Сценарий | Тест |
|---|---|
| выборка: свежая и завершённая не попадают, поездка без координат попадает | `repository/trip: TestListStale_SelectsOnlyActiveTripsWithoutFreshPositions` |
| поездка в очереди повторным тиком не добавляется | `worker/positions: TestPool_ScanOnce/поездка, уже стоящая в очереди…` |
| координата между постановкой и обработкой отменяет отправку | `worker/positions: TestPool_PositionBetweenQueueAndProcessingCancelsPush` |
| переполнение даёт `dropped`, а не блокировку сканера | `worker/positions: TestPool_ScanOnce/переполнение очереди…` |
| пул обрабатывает N задач `POSITION_WORKERS` воркерами | `worker/positions: TestPool_ProcessesTasksWithFixedNumberOfWorkers` |
| по остановке сканер и воркеры завершаются, горутин не остаётся | `worker/positions: TestPool_ScannerStopsOnCancel`, `TestPool_StopFinishesQueuedTasks`, `goleak.VerifyTestMain` |
| ошибка Push Service не роняет воркер | `worker/positions: TestPool_PushErrorDoesNotStopWorker` |
| сохранение координаты обновляет `last_position_at` и откатывается целиком | `repository/trip: TestSavePosition_UpdatesLastPositionAt`, `TestSavePosition_RollsBackAtomically` |
| старая координата не «состаривает» поездку | `repository/trip: TestUpdateLastPosition_OldPositionDoesNotAgeTrip` |
| тики не накладываются | `worker/positions: TestPool_ScannerRunsOnTickAndTicksDoNotOverlap` |

Сценарии лабораторной работы 4:

| Сценарий | Тест |
|---|---|
| каждый gRPC-метод: успех и коды из таблицы маппинга | `grpc/trip/{create,get,finish}`, `grpc/position/{save,list}: TestHandler_Handle`, `grpc/domainerror: TestStatus` |
| конвертация proto ↔ домен, `nil`-времена | `grpc/response: TestTrip`, `TestPositions`, `grpc/request: TestFields` |
| usecase не изменился при переводе гейтвея на gRPC | `usecase/position/*` и `worker/positions` не правились; `gateway/push: TestClient_RequestPosition` |
| producer: ключ, заголовки, тело | `producer/tripevents: TestPublisher_Publish`, `TestRecorder_TripCompleted` |
| ошибка публикации не ломает завершение | `repository/outbox: TestWorker_BrokerFailureDoesNotLoseEvent` |
| consumer создаёт поездку по валидной команде | `consumer/tripcommands: TestHandler_Handle/успех…`, `TestConsumer_CommandFromTopicCreatesTripOnce` |
| повторная доставка `command_id` не создаёт вторую поездку | `usecase/trip/create: TestUsecase_Do/повторная доставка…`, `repository/trip: TestCreateTrip_ConcurrentDeliveriesOfOneCommand_OnlyOneTrip`, `TestConsumer_CommandFromTopicCreatesTripOnce` |
| битое сообщение уезжает в DLQ с заголовками и не блокирует следующие | `consumer/tripcommands: TestHandler_Handle/битый JSON…`, `TestConsumer_CommandFromTopicCreatesTripOnce` |
| DLQ недоступен: оффсет не коммитится, лаг виден в метрике, после восстановления партиция работает дальше | `consumer/tripcommands: TestConsumer_DLQUnavailable_OffsetNotCommittedUntilRecovered` |
| `command_id` откатывается вместе с поездкой | `repository/trip: TestClaimCommand_RolledBackTogetherWithTrip` |

Сценарии лабораторной работы 5:

| Сценарий | Тест |
|---|---|
| последовательность задержек совпадает с формулой, jitter не выходит за коридор | `infra/retry: TestBackoff_Delay`, `TestBackoff_DelayStaysInJitterCorridor` |
| отмена контекста прерывает ожидание, пауза не выходит за бюджет, `Retry-After` учитывается | `infra/retry: TestRetrier_Do` |
| неретраибельная ошибка не повторяется | `infra/retry: TestRetrier_Do/неретраибельная…`, `gateway/push: TestClient_ErrorPolicy`, `infra/kafka: TestDecide` |
| все попытки идут с одним `request_id` | `gateway/push: TestClient_RetriesWithSameRequestID` |
| лимитер: `rps=10` пропускает около 10 в секунду, burst, вызовы из многих горутин | `infra/ratelimit: TestLimiter_Wait` |
| лимитер не блокирует навсегда | `infra/ratelimit: TestLimiter_WaitDoesNotBlockWhenTokenIsBeyondDeadline`, `TestLimiter_CanceledWaitReturnsToken` |
| брейкер: полный цикл, неудачная проба возвращает в `open` | `infra/breaker: TestBreaker_Do` |
| событие пишется в одной транзакции с завершением | `repository/outbox: TestFinish_EventIsSavedInSameTransaction` |
| отказ брокера не теряет событие, после возврата оно уходит | `repository/outbox: TestWorker_BrokerFailureDoesNotLoseEvent` |
| две реплики не публикуют событие дважды | `repository/outbox: TestWorker_TwoReplicasPublishEachEventOnce` |
| порядок событий одной поездки | `repository/outbox: TestRepo_LockPendingKeepsOrderWithinTrip` |

Время в тестах сканера и outbox подменено: тикер спрятан за интерфейсом `clock`, тест сам
отправляет тики в канал. Тесты backoff, лимитера и брейкера идут внутри `testing/synctest`:
часы там виртуальные, `time.Sleep` их переводит и реального времени не занимает.

Интеграционные тесты сами поднимают контейнер с PostgreSQL и накатывают миграции. Каждый
тест создаёт поездку со случайными идентификаторами и удаляет её в `t.Cleanup`, поэтому
тесты изолированы и проходят при повторном запуске.

Если Docker работает внутри Lima или Colima, контейнер-уборщик testcontainers не может
смонтировать сокет. Тесты и так удаляют свой контейнер сами, поэтому уборщик можно отключить:

```bash
DOCKER_HOST=unix://$HOME/.lima/<instance>/sock/docker.sock TESTCONTAINERS_RYUK_DISABLED=true make test-integration
```

## Опрос устаревших поездок

```
              каждые POSITION_CHECK_INTERVAL
 PostgreSQL ──────────────► сканер ──► очередь (канал на POSITION_QUEUE_SIZE) ──► POSITION_WORKERS воркеров ──► Push Service
     ▲       одна выборка     │              ▲                                         │   REQUEST_POSITION,
     │                        │              │ Cancel(tripID)                          │   бюджет PUSH_TASK_TIMEOUT   
     └── POST /positions ─────┘──────────────┘                                         ▼
                                                                             «пришли координату» на устройство
```

- **Сканер** — одна горутина с тикером. На каждом тике один запрос выбирает активные
  поездки, у которых `COALESCE(last_position_at, started_at)` старше
  `POSITION_STALE_AFTER`, первыми те, что молчат дольше всех. Условие по времени считается
  в SQL (`now() - make_interval(secs => …)`). Обход идёт в той же горутине, поэтому тики не
  накладываются: пока обход не закончен, следующий тик не принимается, а `time.Ticker`
  сам выбрасывает пропущенные.
- **Индекс** — частичный по выражению: `(COALESCE(last_position_at, started_at), id) WHERE
  status = 'active'` (миграция `00006`, `CREATE INDEX CONCURRENTLY`). Он покрывает и
  фильтр, и сортировку, а завершённые поездки, которых со временем большинство, в него не
  попадают.
- **Очередь** — буферизованный канал плюс структура «сейчас в очереди» (`pending`,
  `map[tripID]номер задачи` под мьютексом). Проверка «уже в очереди?» и постановка в канал
  делаются под одним мьютексом, поэтому сканер не может поставить поездку дважды.
  Постановка неблокирующая (`select` с `default`): если очередь полна, поездка не ставится,
  растут `tripgo.stale_checks{result="dropped"}` и `tripgo.position_requests{result="dropped"}`,
  в лог пишется `Warn`.
- **Что будет при исчерпании очереди.** Сканер не блокируется и дальше проверяет остальные
  поездки. Дропнутая поездка не теряется: координат по-прежнему нет, и она попадёт в выборку
  на следующем тике. Память не растёт: очередь ограничена, а `pending` не больше её ёмкости
  плюс задачи в работе.
- **Воркеры** запускаются при старте, их ровно `POSITION_WORKERS`, горутина на задачу не
  создаётся. Воркер берёт задачу, проверяет, что она всё ещё в `pending` с тем же номером,
  вызывает Push Service с таймаутом и только после вызова убирает поездку из `pending`. Пока
  идёт вызов, следующий тик видит поездку в очереди и считает её `duplicate`.
- **Отмена.** Сохранение координаты после коммита зовёт `Cancel(tripID)` и убирает поездку
  из `pending`. Задача, которая уже лежит в канале, при обработке отбрасывается: номера нет
  или он другой. Номер нужен на случай, когда поездку успели отменить и поставить заново:
  старая задача не должна отправить второй пуш.
- **Пауза между пушами** — период тикера. Отметку об отправке мы не храним, поэтому
  неответившая поездка снова попадёт в выборку через `POSITION_CHECK_INTERVAL`.
- **Ошибки Push Service** не роняют воркер: гейтвей повторяет временные ошибки в пределах
  `PUSH_TASK_TIMEOUT`, см. раздел «Устойчивость». Если не помогло — `Warn` в лог и
  `result="error"` в метриках. С ЛР4 гейтвей ходит в Push Service по gRPC, см. раздел
  «gRPC и события».
- **Трейсы.** Обход — спан `positions.scan` со спанами SQL внутри. Обработка задачи — спан
  `positions.request` в своём трейсе со span link на обход: она асинхронна и переживает
  исходный тик. Вызов Push Service — дочерний gRPC-спан, контекст уходит в метаданных.
- **Метрики:** `tripgo.stale_checks{result}`, `tripgo.position_requests.queue.size`,
  `tripgo.position_requests.workers.active`, `tripgo.position_requests{result}`,
  `tripgo.position_requests.duration{result}`, `tripgo.positions.saved`.

Остановка, порядок задан в `container.Shutdown`:

1. HTTP-сервер перестаёт принимать запросы и дожидается текущих;
2. сканер останавливается, новые задачи не появляются;
3. очередь закрывается, воркеры дорабатывают то, что в ней осталось. Если общий
   `SHUTDOWN_TIMEOUT` кончился, контекст воркеров отменяется, текущие вызовы
   обрываются, и воркеры выходят;
4. закрываются клиенты Kafka и Push Service, сбрасывается телеметрия, закрывается пул БД.

С ЛР4 перед сканером останавливаются ещё gRPC-сервер и consumer, полный порядок — в
разделе «gRPC и события».

Если остановить воркеры раньше сканера, сканер писал бы в закрытый канал. Если закрыть
пул БД раньше сканера, тик упал бы на запросе. После остановки горутин не остаётся, это
проверяет `goleak`.

### Упрощения

- выборка без `LIMIT`: на десятках тысяч поездок запрос тяжёлый, а большая часть результата
  всё равно не влезет в очередь;
- очередь FIFO: поездка, которая не ответила, на следующем тике встаёт в хвост за остатками
  прошлого тика, хотя молчит дольше них;
- отметка об отправке не хранится: пауза между пушами равна периоду тикера, их нельзя
  развести.

### Сохранение координаты

В одной транзакции: чтение поездки (`404`), проверка `Trip.EnsureActive` (`409`), затем
`UPDATE trips SET last_position_at = GREATEST(last_position_at, $recorded_at) WHERE id = $1
AND status = 'active'` и `INSERT` в `trip_positions`. `GREATEST` в PostgreSQL пропускает
`NULL`, поэтому первая координата просто записывается, а опоздавшая старая не уменьшает
значение: сравнение идёт в самом запросе, без чтения в Go. Условие на статус в `UPDATE`
защищает от гонки с параллельным завершением: ноль строк — `409`.

## gRPC и события

### gRPC-сервер

Контракт — [`contracts/proto/trip/v1/trip_service.proto`](contracts/proto/trip/v1/trip_service.proto),
пакет `tripgo.trip.v1`, сервер слушает `GRPC_ADDR`.

| Метод | Что делает | usecase |
|---|---|---|
| `CreateTrip` | создаёт поездку | `usecase/trip/create` |
| `GetTrip` | поездка по id | `usecase/trip/get` |
| `FinishTrip` | завершает поездку и публикует событие | `usecase/trip/finish` |
| `AddPosition` | сохраняет координату | `usecase/position/save` |
| `ListPositions` | маршрут по `recorded_at`, затем по `id` | `usecase/position/list` |

Кроме них включены `grpc.health.v1.Health` и reflection:

```bash
grpcurl -plaintext localhost:9091 list
grpcurl -plaintext -d '{"trip_id":"'$TRIP_ID'"}' localhost:9091 tripgo.trip.v1.TripService/GetTrip
grpcurl -plaintext localhost:9091 grpc.health.v1.Health/Check
```

В заготовке контракта у `ListPositionsRequest` были `from`, `to` и `limit`. Фильтров нет ни в
usecase, ни в HTTP-контракте, поэтому поля удалены, а их номера и имена объявлены `reserved`,
чтобы их нельзя было случайно переиспользовать с другим смыслом. Время — `google.protobuf.Timestamp`,
`finished_at` и `last_position_at` у активной поездки не заполняются (`nil`), статус — enum с
`TRIP_STATUS_UNSPECIFIED = 0`.

Маппинг доменных ошибок собран в одном месте, `internal/grpc/domainerror.Status`:

| Доменная ошибка | gRPC | HTTP |
|---|---|---|
| валидация (`*trip.ValidationError`, в том числе невалидный UUID или пустое поле в запросе) | `INVALID_ARGUMENT` | `400` |
| `ErrTripNotFound` | `NOT_FOUND` | `404` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` | `409` |
| `ErrDriverBusy` | `ALREADY_EXISTS` | `409` |
| прочее | `INTERNAL` с текстом `internal error`, подробности только в логе | `500` |

Interceptor'ы: трейсы делает stats handler `otelgrpc` (снаружи всего, поэтому `trace_id` есть
в логах), дальше `Logging → Metrics → Recover`. `Recover` стоит внутри, чтобы паника
превращалась в `INTERNAL` до того, как её увидят лог и метрика `rpc.server.duration`.

Конвертация proto ↔ домен живёт только в gRPC-слое (`grpc/request`, `grpc/response`):
у доменных структур нет protobuf-тегов, а `depguard` запрещает `internal/domain` и
`internal/usecase` импортировать `grpc`, `protobuf`, `franz-go` и `internal/generated`.

### Push Service по gRPC

HTTP-реализация гейтвея удалена, вместо неё в `internal/gateway/push` gRPC-клиент.
Переключения по env нет: окружение курса отдаёт только gRPC-адрес. Интерфейс `pusher` в
`worker/positions` прежний, пул воркеров и его тесты не менялись.

- Соединение `grpc.NewClient` создаётся один раз в `container` и переиспользуется всеми
  воркерами, закрывается при остановке.
- Таймаут на попытку — `context.WithTimeout(ctx, PUSH_REQUEST_TIMEOUT)` внутри `RequestPosition`,
  на задачу целиком — `PUSH_TASK_TIMEOUT` в воркере.
- Коды различаются: `UNAVAILABLE` → `ErrUnavailable`, `DEADLINE_EXCEEDED` → `ErrDeadlineExceeded`,
  `RESOURCE_EXHAUSTED` → `ErrRateLimited`, `INVALID_ARGUMENT` → `ErrRejected`. Текст ошибки с
  этим различием попадает в `Warn` воркера, а `rpc.client.duration` пишется с лейблом
  `rpc.grpc.status_code`.

**Дифф в `internal/usecase`.** Из-за перевода гейтвея его нет. Дифф есть по двум другим
пунктам: `usecase/trip/finish` получил зависимость `events` (в ЛР4 публикация после
коммита, с ЛР5 запись в outbox внутри транзакции), а `usecase/trip/create` — ветку для
`CommandID` (идемпотентность команд из Kafka в той же транзакции). HTTP, gRPC и консьюмер
вызывают один и тот же код.

### Топики

Оба топика — JSON по [`contracts/events/README.md`](contracts/events/README.md), клиент — franz-go.

| | `trip.events.v1` | `trip.commands.v1` | `trip.commands.v1.dlq` |
|---|---|---|---|
| Кто пишет | сервис при завершении поездки | человек через Redpanda Console | сервис |
| Кто читает | внешние потребители | сервис, группа `trip-service` | человек |
| Сообщение | `TripCompletedEvent` | `CreateTripCommand` | исходная команда как есть |
| Ключ | `trip_id` | `driver_id` | исходный ключ |
| Заголовки | `event_type: trip.completed`, `event_id` (тот же, что в теле), `content-type: application/json` | `content-type: application/json` | исходные плюс `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at` |

Ключ события — `trip_id`: все события одной поездки попадают в одну партицию и читаются
по порядку. Ключ команды — `driver_id`: команды по одному водителю обрабатываются строго
последовательно, поэтому две команды одному водителю не создают поездки параллельно, а
вторая получает `driver_busy`.

### Producer

Событие о завершении публикует не usecase, а воркер outbox, см. раздел «Transactional
outbox». Сам продюсер (`infra/kafka.Producer`) умеет две вещи:

- `Publish` — одно сообщение с повторами, им пользуется DLQ;
- `PublishBatch` — пачка с ошибкой на каждое сообщение, без повторов на месте. Им пользуется
  outbox: повтор там назначается через `next_attempt_at`.

Идемпотентный режим продюсера franz-go выключен: пока он загружает producer id, таймаут на
запись не соблюдается, и без брокера вызов висел бы до его возвращения. Из-за этого повтор
может записать сообщение дважды, потребители отсеивают дубль по `event_id`.

### Consumer

`infra/kafka.Consumer` — consumer-группа `trip-service` на `trip.commands.v1`.

- **Автокоммит выключен** (`DisableAutoCommit`). Оффсет коммитится `CommitRecords` после
  того, как сообщение обработано или записано в DLQ. Гарантия — at-least-once.
- **Партиции независимы.** На каждую назначенную партицию своя горутина, сообщения внутри
  партиции обрабатываются по порядку. Параллелизм ограничен числом назначенных партиций
  (у `trip.commands.v1` их 3). Опрос идёт с `BlockRebalanceOnPoll`: ребалансировка не
  случается между выборкой и раздачей сообщений по партициям. При отзыве партиции её горутина
  дорабатывает текущее сообщение и коммитит его, только потом партиция отдаётся.
- **Медленная партиция не тормозит остальные.** Опрос не ждёт горутины партиций: выбранные
  сообщения складываются в очередь партиции. Если в очереди набралось 100 сообщений, выборка
  этой партиции ставится на паузу (`PauseFetchPartitions`), когда осталось 50 — возобновляется
  (`ResumeFetchPartitions`). Уже выбранные сообщения не теряются: они остаются в очереди,
  а то, что franz-go успел забрать с брокера, ждёт в его буфере до возобновления.
- **Остановка.** Опрос прекращается, горутины партиций доделывают текущее сообщение,
  клиент выходит из группы. Сообщения, выбранные, но не начатые, не коммитятся и придут
  снова после рестарта.
- **Переподключение.** franz-go сам переподключается к брокеру. Недоступный брокер не роняет
  сервис: ошибки выборки идут в лог `Warn`, HTTP и gRPC продолжают работать.

Обработка одной команды (`consumer/tripcommands.Handler`):

```
сообщение ──► JSON и обязательные поля ──нет──────────────────────────────┐
                    │ да                                                   │
                    ▼                                                      ▼
   usecase/trip/create в одной транзакции:                 DLQ (dlq.reason = invalid_message |
   INSERT processed_commands ON CONFLICT DO NOTHING          driver_busy | processing_failed),
     ├─ строки не вставилось → повтор ─► duplicate          лог Error, result=dlq
     └─ вставилась → INSERT trips, журнал ─┬─ ok                   │
                                           └─ ошибка ─────────────┘
                    │                                              │
                    ▼                                              ▼
              коммит оффсета ◄──────────────────────── записали в DLQ
```

| Что пришло | `dlq.reason` | Итог |
|---|---|---|
| валидная новая команда | — | поездка создана, `result="ok"` |
| тот же `command_id` ещё раз | — | поездка не создаётся, `result="duplicate"` |
| не JSON, невалидный UUID, нет обязательного поля | `invalid_message` | DLQ |
| не прошла доменная валидация (координаты, цена) | `invalid_message` | DLQ |
| новый `command_id`, но водитель занят | `driver_busy` | DLQ |
| любая другая ошибка, например бд | `processing_failed` | DLQ, ретраев нет |
| в DLQ записать не удалось | — | оффсет не коммитится, `Error` в лог, сообщение обрабатывается снова после паузы по `BROKER_BACKOFF_*`. Партиция стоит, пока DLQ недоступен, и продолжает работу сама, когда он вернулся |

Ключ сообщения сверяется с `driver_id` в теле. Если они не совпадают, команда всё равно
обрабатывается, но в лог пишется `Warn`: с неправильным ключом команды одного водителя могут
попасть в разные партиции и обработаться параллельно, это ошибка отправителя.

Неизвестные поля в команде игнорируются, как требует контракт событий. Битое сообщение
не остаётся в партиции: оно уезжает в DLQ, оффсет двигается, следующие сообщения
обрабатываются.

**Идемпотентность** — таблица `processed_commands` (миграция `00007`). `command_id` вставляется
первым в той же транзакции, что и поездка, через `service/idempotency.ClaimCommand`:
`INSERT ... ON CONFLICT (command_id) DO NOTHING RETURNING command_id`. Вставилось — команда
новая. Не вставилось — это повтор, и сервис возвращает поездку, созданную в первый раз.
Внешний ключ на `trips` объявлен `DEFERRABLE INITIALLY DEFERRED`, как у `idempotency_keys`:
строка команды вставляется раньше поездки, а ключ проверяется при `COMMIT`. Почему `command_id`
первым: иначе повтор упёрся бы в индекс активной поездки водителя и уехал бы в DLQ как
`driver_busy`. Если создание поездки упало, `command_id` откатывается вместе с ней. Две
параллельные доставки одной команды (например, во время ребалансировки) не создают две
поездки: вторая ждёт на первичном ключе, пока первая закоммитится, и получает `duplicate`.

### Метрики и трейсы

| Метрика | Где |
|---|---|
| `rpc.server.duration{rpc.method, rpc.grpc.status_code}` | `grpc/interceptor` |
| `rpc.client.duration{rpc.method, rpc.grpc.status_code}` | `gateway/push` |
| `messaging.publish.duration{messaging.destination.name}` | `infra/kafka.Producer` |
| `tripgo.events.published{event_type, result}` | `producer/tripevents` |
| `tripgo.commands.consumed{result}` | `consumer/tripcommands` |
| `tripgo.consumer.lag` | `infra/kafka.Consumer`: лаг группы по `trip.commands.v1` у брокера через `kadm.Client.Lag`, то есть `конец партиции − закоммиченный оффсет`. Считается при каждом сборе метрик, поэтому совпадает с `rpk group describe` |

Трейсы: входящий gRPC (`otelgrpc`), исходящий gRPC в Push Service (`otelgrpc`), спан
`publish <topic>` у продюсера и спан `consume <topic>` на каждое сообщение, внутри которого
видны запросы в бд. Сквозной трейс через Kafka — задание со звёздочкой, оно не сделано:
`consume` начинает новый трейс.

### Остановка

Порядок в `container.Shutdown`:

1. HTTP `Shutdown` и gRPC `GracefulStop` параллельно: новые запросы не принимаются, текущие
   дорабатывают. Если `SHUTDOWN_TIMEOUT` кончился, соединения закрываются принудительно;
2. consumer: перестаёт брать новые команды, дорабатывает текущие, выходит из группы;
3. сканер и воркеры опроса;
4. publisher outbox: дорабатывает текущую пачку. Что не успело уйти, остаётся в таблице и
   уйдёт после рестарта;
5. продюсер Kafka: к этому моменту его больше никто не вызывает — ни outbox, ни DLQ;
6. gRPC-соединение с Push Service, телеметрия, пул БД.

### Упрощения

- ретраев обработки нет: любая необработанная команда уезжает в DLQ, даже если бд просто моргнула.
  Повторяется только запись в DLQ, чтобы не потерять сообщение;
- события в JSON без схемы: тип поля может поменяться, и потребитель узнает об этом в
  рантайме, поэтому входящая команда всегда валидируется.

### Как проверить вручную

```bash
grpcurl -plaintext localhost:9091 list
curl -sS -X POST localhost:8080/api/v1/trips/$TRIP_ID/finish
rpk topic consume trip.events.v1 --num 1 --brokers "$BROKER_BROKERS"
rpk topic consume trip.commands.v1.dlq --num 1 --brokers "$BROKER_BROKERS"
rpk group describe trip-service --brokers "$BROKER_BROKERS"
```

Команды в `trip.commands.v1` кладутся через Redpanda Console (ссылка из `tripgoctl connect`),
ключ — `driver_id`.

## Устойчивость

Каждая попытка вызова Push Service проходит один и тот же путь:

```
воркер ──► ретраи ──► circuit breaker ──► rate limiter ──► SendPush
           пауза и     открыт — отказ      нет токена —     таймаут
           повтор      сразу, без сети     ждём или отказ   PUSH_REQUEST_TIMEOUT
```

Лимитер стоит внутри цикла повторов, потому что Push Service считает физические вызовы:
токен тратит и первая попытка, и каждый повтор. `request_id` у всех попыток одной задачи
одинаковый, поэтому для Push Service повтор — тот же запрос.

### Ретраи

`infra/retry` общий для Push Service и Kafka, что повторять, решает вызывающий.

- Пауза — `min(initial × multiplier^attempt, max)`, случайно уменьшенная не больше чем на
  долю `jitter`. При значениях по умолчанию это 80–100 мс, потом 160–200 мс. Jitter только
  уменьшает паузу, поэтому она никогда не больше `max`.
- Ожидание — `select` на таймере и `ctx.Done()`.
- Если пауза не помещается в оставшийся бюджет, повтора нет: воркер освобождается сразу.
- Для `RESOURCE_EXHAUSTED` пауза берётся из `retry-after` в метаданных ответа (секунды или
  HTTP-дата). Если его нет или он не разбирается, работает обычный backoff. Заглушка курса
  по gRPC `retry-after` не присылает.

| Что | Повторяем | Не повторяем |
|---|---|---|
| Push Service | `UNAVAILABLE`, `DEADLINE_EXCEEDED`, `RESOURCE_EXHAUSTED` | `INVALID_ARGUMENT` и остальные коды, отказ своего лимитера, открытый брейкер |
| Kafka | таймауты, обрыв соединения, ошибки, которые протокол считает временными (`kerr.IsRetriable`) | слишком большое сообщение, нет прав и другие постоянные ошибки |

Попыток три, но бюджет задачи 2 с, поэтому при таймаутах по 1 с успевает пройти две. Бюджет
важнее числа попыток: пока воркер повторяет вызов, он не берёт другие задачи. С
`POSITION_WORKERS=4` и бюджетом 2 с пул в худшем случае разбирает 2 задачи в секунду.

### Rate limiter

`infra/ratelimit` — token bucket на 20 вызовов в секунду с запасом 40, один на все воркеры
процесса. Цифры совпадают с лимитом самого Push Service.

**Когда токенов нет**, вызов ждёт свой токен, если тот появится до дедлайна задачи. Если не
появится, вызов отклоняется сразу и задача считается неуспешной. Опрос координат фоновый, и
подождать доли секунды дешевле, чем потерять задачу до следующего тика. Вечно ждать нельзя:
ожидание ограничено `PUSH_TASK_TIMEOUT`. Отклонённая поездка снова попадёт в выборку на
следующем тике. Ожидающие получают токены в порядке очереди, отменённый вызов токен
возвращает.

Лимит действует на процесс: у трёх реплик он в сумме втрое больше.

### Circuit breaker

`infra/breaker`, задание со звёздочкой. Состояние общее для всех воркеров.

| Состояние | Что происходит | Переход |
|---|---|---|
| `closed` | вызовы идут | `PUSH_BREAKER_FAILURES` ошибок подряд → `open` |
| `open` | отказ сразу, сеть не трогаем, задача — `result="error"` | прошло `PUSH_BREAKER_OPEN_TIMEOUT` → `half-open` |
| `half-open` | проходит не больше `PUSH_BREAKER_SUCCESSES` пробных вызовов, остальным отказ | все пробы успешны → `closed`, любая ошибка → `open` |

Ошибка для брейкера — недоступность, таймаут или неизвестный код. `INVALID_ARGUMENT` и
`RESOURCE_EXHAUSTED` означают, что сервис жив, это успех. Отказ своего лимитера и отмена
ничего не говорят о Push Service и не учитываются. Ответ, который пришёл уже после смены
состояния, тоже не учитывается.

Порог 10, а не 5: когда падает половина вызовов, пять ошибок подряд случаются быстро, и
брейкер закрывал бы дорогу к сервису, до которого ещё можно достучаться повтором.

### Метрики

| Метрика | Что показывает |
|---|---|
| `tripgo.retry.attempts{operation, outcome}` | `retry` — сделан повтор, `success` — повтор помог, `exhausted` — кончились попытки или бюджет |
| `tripgo.ratelimit.decisions{operation, result}` | `allowed` — токен был сразу, `throttled` — пришлось ждать или отказать |
| `tripgo.breaker.transitions{operation, state}` | в какое состояние перешёл брейкер |

## Transactional outbox

Раньше `finish` публиковал событие после коммита, и оно терялось, если брокер лежал или
процесс падал между коммитом и отправкой. Теперь событие пишется в `outbox_events`
(миграция `00008`) в той же транзакции, что и завершение: либо сохранилось и то и другое,
либо ничего. Ручка `finish` в Kafka не ходит и от брокера не зависит.

```
finish ──► BEGIN; UPDATE trips; INSERT журнал; INSERT outbox_events; COMMIT
                                                      │
worker/outbox, раз в OUTBOX_POLL_INTERVAL ◄───────────┘
   BEGIN; SELECT … FOR UPDATE SKIP LOCKED; публикация в Kafka;
   UPDATE published_at или attempts, last_error, next_attempt_at; COMMIT
```

- **Несколько реплик.** `SKIP LOCKED` пропускает строки, которые уже взяла другая реплика,
  поэтому одно событие одновременно публикует только одна.
- **Неудача.** `attempts` растёт, в `last_error` пишется причина, `next_attempt_at`
  сдвигается по тому же backoff (`BROKER_BACKOFF_*`). Попытки не ограничены: событие ждёт,
  пока брокер вернётся.
- **Порядок.** Событие берётся, только если у той же поездки нет более раннего
  неопубликованного. Для этой проверки есть второй частичный индекс, по `aggregate_id`. Ключ
  в Kafka — `trip_id`, поэтому и в топике порядок сохраняется.
- **Очередь накопилась.** Если пачка ушла целиком, следующая берётся сразу, без ожидания
  тика.
- **Гарантия — at-least-once.** Процесс может упасть после записи в Kafka и до коммита
  `published_at`, тогда событие уйдёт ещё раз с тем же `event_id`. Дубль отсеивает
  потребитель.

| Метрика | Что показывает |
|---|---|
| `tripgo.outbox.pending` | сколько событий ждут публикации |
| `tripgo.outbox.published{result}` | попытки публикации: `ok` или `error` |
| `tripgo.outbox.age` | возраст самого старого неопубликованного события на каждом проходе |

Упрощения: опубликованные строки не удаляются, таблица растёт; пока идёт публикация пачки,
открыта транзакция (не дольше `BROKER_REQUEST_TIMEOUT`).

Проверить руками: остановить брокер, завершить поездку, посмотреть строку, запустить брокер.

```sql
SELECT id, published_at, attempts, last_error FROM outbox_events ORDER BY created_at DESC LIMIT 5;
```

## Observability

Метрики и трейсы уходят по OTLP в коллектор, логи — JSON в stdout. Как проверить:

- Jaeger (ссылка из `tripgoctl connect`): в трейсе запроса виден корневой спан
  `POST /api/v1/trips` и вложенные `BEGIN`, `INSERT trips`, `INSERT trip_status_history`, `COMMIT`;
- Grafana: `http_server_request_duration_seconds`, `tripgo_trips_created_total`;
- `trace_id` из записи `request handled` находит этот же трейс в Jaeger.

## Решения

### Кодогенерация и валидация

`oapi-codegen` генерирует типы, chi-сервер и встроенную спеку
(`api/oapi-codegen.yaml`), но только для пяти операций этой работы. Nullable-поля
генерируются как `nullable.Nullable`, поэтому `finished_at` и `last_position_at`
отдаются явным `null`, как в примерах контракта.

Тело запроса проверяется по той же спеке middleware `oapi-codegen/nethttp-middleware`
(kin-openapi): обязательные поля, диапазоны координат, `price >= 0`,
`additionalProperties: false`. Правила не дублируются руками и не расходятся с
контрактом. В домене (`trip.CreateParams.Validate`) те же инварианты проверяются
ещё раз, потому что сервис будут вызывать не только по HTTP (в ЛР4 появится Kafka).

### Уровень изоляции — `READ COMMITTED`

Это уровень PostgreSQL по умолчанию, и его достаточно: оба правила, чувствительные
к гонкам, держатся не на уровне изоляции, а на конкретных механизмах.

- **Две активные поездки у водителя** запрещает частичный уникальный индекс. Он
  работает на любом уровне изоляции.
- **Двойное завершение** запрещает условный `UPDATE ... WHERE status = 'active'`.
  В `READ COMMITTED` второй `UPDATE` ждёт блокировку строки, затем перепроверяет
  `WHERE` на уже закоммиченной версии и ничего не обновляет.

`REPEATABLE READ` и `SERIALIZABLE` здесь ничего бы не добавили. При этом
параллельные запросы стали бы получать ошибки сериализации (`40001`), и под них
пришлось бы писать ретраи. Уровень задаётся при создании менеджера в `internal/container`
(`transaction.NewManager(pool, pgx.ReadCommitted, …)`), так что при необходимости
его легко поменять.

### Менеджер транзакций

`internal/infra/postgres/transaction/manager.go`, интерфейс
`Do(ctx, fn func(ctx) error) error`.

- `Do` открывает транзакцию через `pool.BeginTx` с заданным уровнем изоляции,
  кладёт `pgx.Tx` в `context` под приватным ключом и вызывает `fn` с новым контекстом.
- `fn` вернула `nil` — `COMMIT`. Вернула ошибку — `ROLLBACK`, ошибка уходит
  наружу. Паника — `ROLLBACK` и паника пробрасывается дальше, в HTTP её ловит
  `middleware.Recover` и отвечает `500`. `ROLLBACK` выполняется на контексте без отмены
  (`context.WithoutCancel` + таймаут): откатиться надо и тогда, когда клиент уже
  отключился.
- `BEGIN` и `COMMIT` ограничены тем же таймаутом `DATABASE_QUERY_TIMEOUT`.
- Репозиторий получает исполнителя через `Manager.Querier(ctx)`. Если в
  контексте есть транзакция, запрос идёт через неё, если нет — через пул.
  Транзакция не передаётся аргументом, поэтому usecase не знает про `pgx` и зависит
  только от своего интерфейса `txManager`.
- Вложенный `Do` видит транзакцию в контексте и просто вызывает `fn` в ней, вторую
  не открывает. Коммитит или откатывает только внешний `Do`.
- Вызов репозитория вне `Do` работает через пул: каждый запрос выполняется в
  своей автокоммит-транзакции.

Создание поездки — это один `Do`: `INSERT` в `trips` и `INSERT` в
`trip_status_history`. Завершение — тоже один `Do`: чтение, условный `UPDATE` и
запись в журнал.

### Запрет двух активных поездок

```sql
CREATE UNIQUE INDEX trips_driver_id_active_uniq ON trips (driver_id) WHERE status = 'active';
```

Проверка `SELECT` перед `INSERT` не работает: оба параллельных запроса пройдут
её раньше, чем кто-то из них вставит строку. Уникальный индекс проверяет
вставку атомарно. Второй `INSERT` ждёт, чем закончится транзакция первого,
и получает ошибку `23505`. Репозиторий распознаёт её по коду и имени индекса и
превращает в `trip.ErrDriverBusy`, а `http/domainerror` отдаёт `409 driver_busy`. После
завершения поездки строка перестаёт попадать в индекс, и водитель может взять
новую.

### Завершение без гонок

Переход описан в домене, но от гонки защищает база. Usecase внутри транзакции читает
поездку, вызывает `Trip.Finish` и сохраняет результат запросом
`UPDATE trips SET status='completed', finished_at=… WHERE id=$1 AND status='active'`.

- Поездки нет — `Fetch` даёт `404 trip_not_found`.
- Поездка уже завершена — `Trip.Finish` даёт `409 trip_completed`, записи в базу нет.
- Два одновременных `finish` оба прочитали `active` и прошли проверку в домене. Второй
  `UPDATE` ждёт блокировку строки, перепроверяет `WHERE` на закоммиченной версии и
  обновляет ноль строк. Репозиторий превращает это в `trip.ErrTripCompleted`, поэтому
  ответы — один `200` и один `409`, а `finished_at` не перезаписывается.

Если убрать условие из `UPDATE`, второй запрос перезапишет `finished_at` и добавит лишнюю
запись в журнал.

### Прочее

- `id` поездки — UUIDv7: он растёт во времени, поэтому вставки в индекс
  первичного ключа идут в конец b-tree.
- Время обрезается до микросекунд (точность `timestamptz`), чтобы ответ на
  создание совпадал с последующим `GET`.
- `/health` в базу не ходит. Это liveness: если бы он зависел от базы, падение
  PostgreSQL привело бы к перезапуску всех подов сервиса, хотя сами они исправны.
  `/ready` делает `Ping` с таймаутом `DATABASE_QUERY_TIMEOUT` и при ошибке
  отвечает `503`, чтобы балансировщик перестал слать трафик.
- Graceful shutdown: по `SIGINT`/`SIGTERM` вызывается `http.Server.Shutdown`
  (новые соединения не принимаются, текущие запросы дорабатывают), затем
  закрывается пул. Если сервис не уложился в `SHUTDOWN_TIMEOUT`, соединения
  закрываются принудительно, и в лог пишется ошибка.

### Идемпотентность `POST /api/v1/trips`

Заголовок необязательный. Без него создание работает как обычно.

| Запрос | Ответ |
|---|---|
| первый с этим ключом | `201`, поездка создана |
| повтор с тем же ключом и тем же телом | `200` и та же поездка, вторая не создаётся |
| тот же ключ, другое тело | `409 idempotency_conflict` |

- **Где логика.** `internal/service/idempotency.Service.Claim`: занимает ключ, а если он уже
  занят, сравнивает отпечаток и возвращает id созданной поездки или
  `ErrIdempotencyConflict`. Usecase создания вызывает его внутри своей транзакции.
- **Хранение.** Таблица `idempotency_keys` (миграция `00003`): ключ, sha256-отпечаток
  запроса, `trip_id`, время создания. Отпечаток считается по разобранным
  параметрам, а не по сырому телу, поэтому пробелы и порядок полей в JSON на него
  не влияют.
- **Порядок в транзакции.** Внутри того же `Do`, что и создание поездки, ключ
  занимается **первым**, до вставки в `trips`. Иначе параллельный повтор упал бы
  на индексе активной поездки водителя и получил `409 driver_busy` вместо той же
  поездки. Внешний ключ `trip_id` объявлен `DEFERRABLE INITIALLY DEFERRED` и
  проверяется при `COMMIT`, когда поездка уже вставлена.
- **Конкурентность.** Ключ занимается запросом
  `INSERT ... ON CONFLICT (key) DO UPDATE ... WHERE created_at < срок RETURNING key`.
  Параллельный запрос с тем же ключом ждёт на первичном ключе, пока первая
  транзакция закончится. Потом он видит занятый ключ, сравнивает отпечаток и
  отдаёт ту же поездку (`200`) или `409`.
- **Время жизни — 24 часа** (`IDEMPOTENCY_KEY_TTL`), столько же хранит ключи Stripe.
  После этого тот же ключ можно занять заново: тот же запрос перезаписывает
  просроченную запись. Физически старые строки пока не удаляются, чистку можно
  будет сделать фоновой задачей в ЛР3.
- **Неудачи не запоминаются.** Если создание упало (`driver_busy`, `400`, `500`),
  транзакция откатывается вместе с ключом, и повтор с тем же ключом выполнится
  заново.
- **Повтор отдаёт текущее состояние поездки.** Если её уже завершили, в ответе
  будет `status: completed`.
- **Область видимости ключа.** Ключ глобальный, не привязан к пользователю. Это
  допустимо, потому что клиент генерирует его как UUID.

### Домен и ошибки

Доменные ошибки объявлены в `domain/trip/errors.go`. Ошибка валидации — отдельный тип
`ValidationError` с полями и причинами. HTTP-статусы домен не видит: `switch` по
`errors.Is` и `errors.As` написан один раз, в `http/domainerror.Problem`, а хендлер
передаёт ошибку туда, не разбирая. Неизвестная ошибка становится `500` с общим
текстом. Подробности пишутся в лог и в спан, клиент их не видит. Запись в лог делает
только `domainerror.Write` и только для 5xx, поэтому одна ошибка логируется один раз.

Правила валидации записаны тегами `validate` прямо на `trip.Params` и `trip.Point` и
проверяются `go-playground/validator`. Тег `field` задаёт имя поля в ошибке, такое же, как
в API: `start_point.latitude`, а не `Start.Latitude`. Валидатор создаётся один раз на пакет:
библиотека рассчитана на это, потокобезопасна и кеширует разбор структур.

### Телеметрия

- **Провайдеры передаются явно**, глобальных `otel.SetTracerProvider` нет. Единственная
  глобальная настройка — `otel.SetErrorHandler`, у SDK нет другого способа направить
  ошибки экспорта в JSON-лог.
- **Порядок middleware** `Recover → Tracing → Logging → Metrics` задан в `http/router`.
  `Tracing` стоит снаружи `Logging`, поэтому в записи о запросе есть `trace_id`. Спан
  лежит в контексте запроса, а `trace_id` и `span_id` добавляет в запись обёртка над
  `slog.Handler` в `infra/telemetry/logger.go`.
- **`Recover` стоит снаружи спана**, поэтому в его записи о панике нет `trace_id`. Связать
  панику с трейсом можно через запись `request handled` от `Logging`: она сделана внутри спана.
- **Паника в `Logging`, `Metrics` и `Tracing`** учитывается как `500`: запись и метрика
  делаются в `defer`, а `active_requests` не остаётся завышенным.
- **`http.route` — только шаблон.** С `tripId` в лейбле каждая поездка создала бы свою
  временную серию, метрика перестала бы агрегироваться, а Prometheus съел бы память.
  Путь, которого нет в роутере, идёт с пустым `route`.
- **HTTP-метрики написаны руками.** `otelhttp` не знает шаблон маршрута chi и не кладёт
  `http.route` в метрики, поэтому он отвечает только за спан. `active_requests` растёт до
  маршрутизации, поэтому маршрут сопоставляется заранее через `chi.Routes.Match`.
- **Корзины гистограмм заданы явно.** Корзины SDK по умолчанию рассчитаны на миллисекунды,
  а значения у нас в секундах.
- **Запросы в БД инструментированы на уровне пула** через `otelpgx`, репозиторий про
  телеметрию не знает. `otelpgx` не ставит `db.collection.name`, а его
  `db.client.operation.duration` содержит только `pgx.operation.type`. Поэтому
  `infra/postgres/tracer.go` дополняет его спаны и сам пишет гистограмму с лейблами из
  каталога. Метрики самого `otelpgx` отключены, иначе инструменты конфликтовали бы.
- **`error.type` с низкой кардинальностью:** код SQLSTATE или тип ошибки, но не текст.
  `4xx` спан ошибкой не помечает: это ошибка клиента, а не поломка сервиса.
- **Недоступный коллектор** ничего не ломает. Экспортёры подключаются лениво и отправляют
  из фона, запрос их не ждёт. В лог уходит `WARN telemetry export failed`.
- **`tripgo.trips.active`** из каталога телеметрии читает `count(*)` в момент сбора.
  Если база недоступна, точка пропускается: разрыв на графике честнее ложного нуля.
- **Порядок остановки:** HTTP-сервер, затем телеметрия, затем пул. Телеметрия раньше пула,
  потому что финальный сбор метрик читает `tripgo.trips.active` из базы.

### Docker

`deploy/Dockerfile`, собирается командой `make docker-build`.

- Две стадии. `golang:1.27-alpine` собирает статический бинарь
  (`CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`). Итоговый образ —
  `gcr.io/distroless/static-debian12:nonroot`, в нём только бинарь: нет исходников,
  тулчейна, кеша сборки, shell и пакетного менеджера.
- Процесс запускается не от root: `USER nonroot`, uid 65532.
- `.dockerignore` построен по белому списку: в контекст сборки попадают только
  `go.mod`, `go.sum`, `api/`, `cmd/`, `internal/` без `*_test.go`. `.git`, `.env`,
  `.tripgo/`, `course/` и прочее не попадают.
- Кеш модулей и сборки подключается через `--mount=type=cache`: он ускоряет
  пересборку и не попадает в слои образа.
- **Размер итогового образа — 38,1 МБ.**
- `make docker-run` запускает контейнер в сети хоста с переменными из `.env`,
  поэтому он видит PostgreSQL по тому же адресу, что и `make run`.

