# Trip Service

Сервис поездок курса «Разработка микросервисов на Go» (лабораторная работа 4).
Через HTTP и gRPC можно создать, получить и завершить поездку, а также сохранять
и читать её маршрут. Данные хранятся в PostgreSQL. Сервис принимает команды
создания поездок из Kafka и публикует событие о завершении.

Стек включает `net/http` и `chi`, gRPC и Protobuf, `pgx/v5`, `squirrel`,
`goose`, `franz-go`, `cleanenv`, `slog` и OpenTelemetry.

## Запуск

Нужны Go 1.26.7+ и [`tripgoctl`](https://github.com/course-go-autumn-2026/course-infra).
Для регенерации кода понадобится `protoc`, для ручной проверки gRPC — `grpcurl`.

```bash
# 1. Поднять PostgreSQL, телеметрию, Push Service и Redpanda
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect

# 2. Скачать зависимости и накатить миграции
make install
make migrate

# 3. Запустить сервис
make run
```

`tripgoctl connect` подготавливает локальное подключение и выводит адреса
Grafana, Jaeger, Prometheus и Redpanda Console. Пример переменных для запуска
сервиса находится в [`.env.example`](.env.example).

### Команды Makefile

| Команда | Что делает |
|---|---|
| `make help` | список команд |
| `make install` | скачать зависимости |
| `make build` | собрать бинарь в `bin/trip-service` |
| `make run` | запустить сервис (параметры — через `ARGS`) |
| `make dashboard` | импортировать дашборд телеметрии в Grafana |
| `make generate` | сгенерировать OpenAPI, Protobuf, gRPC-код и моки |
| `make migrate` / `migrate-down` / `migrate-status` | применить / откатить последнюю / показать статус миграций |
| `make migrate-create NAME=...` | создать новую SQL-миграцию |
| `make format` / `make lint` | форматирование и линтеры |
| `make test` | запустить тесты с `-race -count=2` и показать итоговое покрытие |
| `make test-integration` | дважды проверить PostgreSQL и обработку команд через Redpanda с `-race` |

Для интеграционных тестов нужны PostgreSQL и Redpanda из
`tripgoctl environment start` и применённые миграции. `Makefile` читает
`DATABASE_URL` и `BROKER_BROKERS` из `.env`.

```bash
make lint
make test
make migrate
make test-integration
```

Каждый интеграционный тест создаёт записи со своими UUID и удаляет их после
выполнения. Unit-тесты покрывают доменные переходы и валидацию, сценарии usecase
с `gomock`, маппинг ошибок в `Problem` и HTTP-обработчики через `httptest`.
Интеграционные тесты проверяют репозиторий, откат при ошибке и обработку команд
из Kafka с проверкой БД, DLQ и коммита оффсета. Тест команд создаёт временные
топики и consumer-группу и удаляет их после прогона. Моки обновляются через
`make generate`.

Результаты мутационного тестирования домена и usecase — в [отчёте](docs/mutation-testing.md).

## Конфигурация

Все параметры читаются из окружения (Makefile подхватывает `.env`). Если задан
`CONFIG_PATH`, сначала читается YAML-файл, затем env-переменные его перекрывают.
Обязательные параметры и положительные значения таймаутов проверяются на старте:
сервис не запустится с неполным конфигом или нулевым таймаутом.
Если PostgreSQL недоступна (`Ping` на старте не прошёл), сервис тоже не стартует.

| Переменная | Обязательная | По умолчанию | Описание |
|---|---|---|---|
| `HTTP_ADDR` | да | — | адрес HTTP-сервера, например `:8080` |
| `GRPC_ADDR` | да | — | адрес gRPC-сервера, например `:9091` |
| `LOG_LEVEL` | да | — | `debug` / `info` / `warn` / `error` |
| `SHUTDOWN_TIMEOUT` | да | — | общий бюджет остановки серверов и закрытия ресурсов |
| `ENV` | нет | `local` | имя окружения в логах и телеметрии |
| `LOG_FORMAT` | нет | `json` | JSON в stdout; `pretty` включает PrettyHandler при `ENV=local` для ручного запуска |
| `CONFIG_PATH` | нет | — | путь к YAML-конфигу, например `config/local.yaml` |
| `HTTP_READ_HEADER_TIMEOUT` | нет | `5s` | `http.Server.ReadHeaderTimeout` |
| `HTTP_READ_TIMEOUT` | нет | `10s` | `http.Server.ReadTimeout` |
| `HTTP_WRITE_TIMEOUT` | нет | `10s` | `http.Server.WriteTimeout` |
| `HTTP_IDLE_TIMEOUT` | нет | `60s` | `http.Server.IdleTimeout` |
| `DATABASE_URL` | да | — | строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS` | да | — | максимальный размер пула |
| `DATABASE_MIN_CONNS` | да | — | минимальный размер пула |
| `DATABASE_MAX_CONN_LIFETIME` | да | — | время жизни соединения |
| `DATABASE_CONNECT_TIMEOUT` | да | — | таймаут подключения |
| `DATABASE_QUERY_TIMEOUT` | да | — | таймаут одного запроса к БД |
| `OTEL_SERVICE_NAME` | нет | `trip-service` | имя сервиса в телеметрии |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | да | — | базовый адрес OTLP коллектора; его создаёт `tripgoctl` в `.env` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | нет | `http/protobuf` | транспорт экспорта: `http/protobuf` |
| `OTEL_TRACES_SAMPLER` | нет | `parentbased_always_on` | стандартная настройка сэмплирования OTel |
| `OTEL_RESOURCE_ATTRIBUTES` | нет | — | дополнительные атрибуты ресурса OTel |
| `POSITION_CHECK_INTERVAL` | нет | `30s` | период поиска поездок без свежих координат |
| `POSITION_STALE_AFTER` | нет | `60s` | возраст последней координаты, после которого нужен опрос |
| `POSITION_WORKERS` | нет | `4` | число воркеров, отправляющих запросы координат |
| `POSITION_QUEUE_SIZE` | нет | `100` | ёмкость очереди запросов |
| `PUSH_GRPC_ADDR` | да | — | gRPC-адрес Push Service из `.env`, созданного `tripgoctl` |
| `PUSH_REQUEST_TIMEOUT` | нет | `1s` | таймаут одной попытки запроса в Push Service |
| `BROKER_BROKERS` | да | — | адреса брокеров Redpanda через запятую, из `.env`, созданного `tripgoctl` |
| `BROKER_PUBLISH_TIMEOUT` | нет | `1s` | таймаут публикации события и записи в DLQ |
| `BROKER_COMMIT_TIMEOUT` | нет | `1s` | таймаут коммита оффсетов, выхода из группы и сбора лага |
| `TRIP_EVENTS_TOPIC` | нет | `trip.events.v1` | топик событий поездок |
| `TRIP_COMMANDS_TOPIC` | нет | `trip.commands.v1` | топик команд создания поездок |
| `TRIP_COMMANDS_DLQ_TOPIC` | нет | `trip.commands.v1.dlq` | топик необработанных команд |
| `CONSUMER_GROUP` | нет | `trip-service` | группа consumer |

Пример значений — в [`.env.example`](.env.example).

## Наблюдаемость

HTTP-запросы проходят через `Recover → Tracing → Logging → Metrics → роутер`.
Итоговый лог пишется один раз после обработки запроса; `http.route` и имя спана
содержат шаблон маршрута, поэтому UUID поездки не попадает в лейблы.
Ошибки `5xx` и паники отмечаются на спане; паника возвращает `500 internal_error`.
Внутренние ошибки пишутся с уровнем `Error`, ожидаемые ошибки клиента — с `Info`.
По умолчанию во всех окружениях логи пишутся в JSON в stdout. Для ручного
локального запуска можно задать `LOG_FORMAT=pretty`: существующий PrettyHandler
остаётся в `internal/lib/logger/handlers`.

`otelpgx` подключён к пулу PostgreSQL. Для SQL-запросов собираются спаны и
`db.client.operation.duration` с именем операции, таблицей и типом ошибки.
Счётчики `tripgo.trips.created` и `tripgo.trips.completed` увеличиваются после
успешной транзакции; повтор по ключу идемпотентности не увеличивает `created`.
Gauge `tripgo.trips.active` считывает количество активных поездок из PostgreSQL
во время сбора метрик.
Трейсы и метрики отправляются по OTLP; отсутствие коллектора не блокирует
обработку запросов.
Для лабораторной работы 3 также собираются `tripgo.positions.saved`,
`tripgo.stale_checks{result}`, размер очереди, число занятых воркеров,
результат и длительность вызова Push Service. Спан воркера связан со спаном
соответствующего обхода сканера через `span link`.

Для unary и streaming RPC сервер применяет восстановление после паники,
логирование, трассировку и сбор `rpc.server.duration`. Вызовы Push Service
измеряются через `rpc.client.duration`. Обе метрики помечены именем RPC и
gRPC-кодом. Контекст W3C TraceContext передаётся через метаданные gRPC и
заголовки Kafka.

| Метрика Kafka | Что показывает |
|---|---|
| `messaging.publish.duration` | время публикации по топику |
| `tripgo.events.published` | результаты отправки событий `ok` и `error` по типу события |
| `tripgo.commands.consumed` | результаты обработки команд `ok`, `duplicate` и `dlq` |
| `tripgo.consumer.lag` | отставание группы по закоммиченным оффсетам всех партиций топика команд |

### Дашборд Grafana

Готовый дашборд лежит в [`observability/grafana/trip-service.json`](observability/grafana/trip-service.json).
Он показывает счётчики созданных, завершённых и активных поездок, HTTP-запросы
по статусу, длительность HTTP и SQL-запросов, активные HTTP-запросы и долю 5xx.
Для работы 3 добавлены результаты проверок поездок и запросов координат,
размер очереди, число занятых воркеров, p95 времени запроса в Push Service
и счётчик сохранённых координат.
Данные берутся из Prometheus; ссылка на Jaeger открывает поиск трейсов.
Логи локально запущенного сервиса смотрите в stdout `make run`.

После `tripgoctl environment start` и запуска сервиса импортируйте дашборд:

```bash
make dashboard
```

Откройте Grafana по адресу из `tripgoctl connect` и найдите дашборд
«Trip Service · телеметрия» в разделе **Dashboards**. Для типового локального
окружения работы 3 доступна [прямая ссылка](http://localhost:23300/d/tripgo-trip-service).
Другой адрес Grafana можно передать через `GRAFANA_URL`.
Повторный импорт не перезаписывает правки из интерфейса; для явного обновления
из JSON запустите `make dashboard OVERWRITE=true`. Значение завершённых поездок
появится после первого успешного завершения. Графикам со скоростью и
перцентилями нужны минимум две точки метрик за последние пять минут.

## API

Контракт: [`contracts/openapi/trip-service.openapi.yaml`](contracts/openapi/trip-service.openapi.yaml).
Ошибки отдаются в формате `application/problem+json`.

| Метод и путь | Ответы |
|---|---|
| `POST /api/v1/trips` | `201` поездка создана (+ `Location`), `200` повтор по `Idempotency-Key`, `400`, `409 driver_busy`, `409 idempotency_conflict`, `500` |
| `GET /api/v1/trips/{tripId}` | `200`, `400`, `404 trip_not_found`, `500` |
| `POST /api/v1/trips/{tripId}/finish` | `200`, `400`, `404 trip_not_found`, `409 trip_completed`, `500` |
| `POST /api/v1/trips/{tripId}/positions` | `201`, `400 invalid_request`, `404 trip_not_found`, `409 trip_completed`, `500` |
| `GET /api/v1/trips/{tripId}/positions` | `200`, `400`, `404 trip_not_found`, `500` |
| `GET /health` | `200`, пока процесс жив; в БД не ходит |
| `GET /ready` | `200`, если БД доступна, иначе `503` |

### gRPC

Сервис `tripgo.trip.v1.TripService` слушает `GRPC_ADDR`. Включены gRPC health
check и reflection. Контракт находится в [`trip_service.proto`](contracts/proto/trip/v1/trip_service.proto).

| RPC | Результат |
|---|---|
| `CreateTrip` | создаёт поездку и возвращает `Trip` |
| `GetTrip` | возвращает `Trip` по идентификатору |
| `FinishTrip` | завершает поездку и возвращает `Trip` |
| `AddPosition` | сохраняет и возвращает `Position` |
| `ListPositions` | возвращает точки маршрута с фильтрами `from`, `to` и `limit` |
| `WatchTripPositions` | отправляет новые `Position` в открытый поток |

| Ошибка | Код gRPC |
|---|---|
| Ошибка валидации | `INVALID_ARGUMENT` |
| `ErrTripNotFound` | `NOT_FOUND` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` |
| `ErrDriverBusy` | `ALREADY_EXISTS` |
| Остальные ошибки usecase | `INTERNAL` |

`WatchTripPositions` принимает один `trip_id`. После коммита сохранения точки
все подписчики этой поездки получают обновление. Историю возвращает
`ListPositions`. У каждой подписки свой буфер на 16 точек. При переполнении
закрывается поток медленного клиента, остальные продолжают получать точки.
Подписка также завершается после коммита `FinishTrip`, при отмене RPC клиентом
и при остановке сервиса.

## Kafka

| Топик | Сообщение | Ключ | Заголовки |
|---|---|---|---|
| `trip.events.v1` | `TripCompletedEvent` | `trip_id` | `event_type=trip.completed`, `event_id`, `content-type=application/json`, `traceparent` и `tracestate` при наличии |
| `trip.commands.v1` | `CreateTripCommand` | `driver_id` | `content-type=application/json`, `traceparent` для продолжения трейса |
| `trip.commands.v1.dlq` | исходное сообщение с ошибкой обработки | исходный ключ | исходные заголовки и поля DLQ из списка ниже |

Форматы JSON и примеры сообщений есть в [контрактах Kafka](contracts/events/README.md).

### Событие завершения поездки

После коммита завершения поездки сервис публикует `TripCompletedEvent` в
`trip.events.v1`. Событие содержит JSON, ключ `trip_id` и заголовки `event_type`,
`event_id`, `content-type`. Один и тот же `event_id` записывается в тело и
заголовок. Спан `publish` продолжает трейс HTTP- или gRPC-запроса, его контекст
передаётся в заголовке `traceparent`.

Событие может потеряться, если процесс остановится между коммитом и отправкой
или брокер не примет сообщение. При ошибке публикации сервис пишет `Error` и
увеличивает `tripgo.events.published{result="error"}`. Поездка уже завершена,
HTTP-клиент получает `200`. Длительность отправки измеряет
`messaging.publish.duration`.

### Обработка команд и DLQ

Группа `trip-service` читает команды батчами. Внутри партиции сообщения
обрабатываются по порядку, разные партиции обрабатываются параллельно.
Доставка имеет семантику **at-least-once**. Поездка и запись в
`processed_commands` сохраняются в одной транзакции.

| Результат | Действие consumer |
|---|---|
| Поездка создана | После коммита в PostgreSQL оффсет готов к коммиту, метрика получает `ok` |
| `command_id` уже обработан | Повтор засчитывается как `duplicate`, оффсет готов к коммиту |
| Ошибка разбора, валидации или обработки | Исходное сообщение отправляется в DLQ. После подтверждения брокера оффсет готов к коммиту, метрика получает `dlq` |
| Ошибка отправки в DLQ или коммита оффсета | Consumer перезапускает сессию и возобновляет чтение с сохранённой позиции группы |

Автокоммит отключён. В конце батча consumer коммитит последнюю обработанную
позицию каждой партиции. При сбое перед коммитом оффсета повторная доставка
успешной команды определяется по `command_id`.

В DLQ сохраняются исходные тело, ключ и заголовки. Дополнительные заголовки
содержат причину `dlq.reason`, текст ошибки `dlq.error`, исходные топик,
партицию и оффсет `dlq.original_topic`, `dlq.original_partition`,
`dlq.original_offset` и время ошибки `dlq.occurred_at`. Успешная отправка
в DLQ логируется с уровнем `Error`.

## Ручная проверка ЛР4

После запуска сервиса проверьте reflection и сравните ответы HTTP и gRPC для
одной активной поездки. Подставьте её UUID вместо `<uuid>`.

```bash
TRIP_ID='<uuid>'
grpcurl -plaintext localhost:9091 list
curl -fsS "http://localhost:8080/api/v1/trips/$TRIP_ID"
grpcurl -plaintext -d "{\"trip_id\":\"$TRIP_ID\"}" localhost:9091 tripgo.trip.v1.TripService/GetTrip
```

Для проверки подписки запустите в одном терминале `WatchTripPositions`.

```bash
grpcurl -plaintext -d "{\"trip_id\":\"$TRIP_ID\"}" localhost:9091 tripgo.trip.v1.TripService/WatchTripPositions
```

Из другого терминала, задав тот же `TRIP_ID`, добавьте точку.

```bash
RECORDED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
grpcurl -plaintext -d "{\"trip_id\":\"$TRIP_ID\",\"coordinates\":{\"latitude\":55.75,\"longitude\":37.62},\"recorded_at\":\"$RECORDED_AT\"}" localhost:9091 tripgo.trip.v1.TripService/AddPosition
```

Дождитесь точки в первом терминале и завершите поездку. Подписчик должен
завершить чтение после `FinishTrip`.

```bash
grpcurl -plaintext -d "{\"trip_id\":\"$TRIP_ID\"}" localhost:9091 tripgo.trip.v1.TripService/FinishTrip
```

Проверьте `TripCompletedEvent` в `trip.events.v1`. В Redpanda Console
опубликуйте в `trip.commands.v1` валидную команду, повтор той же команды
и битое сообщение. После повтора убедитесь, что для первого `command_id`
создалась ровно одна поездка. Для битого сообщения используйте ключ свободного
водителя, затем отправьте валидную команду с новым `command_id` и тем же ключом.
Проверьте, что битое сообщение ушло в DLQ, следующая команда создала поездку,
а lag стал нулевым. Готовые команды `rpk` с адресом брокера выводит
`tripgoctl connect`. Во время перезапуска брокера проверьте, что HTTP отвечает,
а после запуска брокера consumer снова обрабатывает команды.

Для проверки сквозной трассировки скопируйте заголовок `traceparent` из
опубликованного `TripCompletedEvent` в Kafka-заголовки новой валидной
`CreateTripCommand`. Найдите в Jaeger один `trace_id` со спанами
`publish`, `consume` и запросами создания поездки в PostgreSQL.
К PR из `homework/04` в `main` приложите скриншот сообщения из DLQ в Redpanda Console.

## Опрос устаревших поездок

```text
сканер → ограниченная очередь → фиксированный пул воркеров → Push Service
```

Каждые `POSITION_CHECK_INTERVAL` сканер одним SQL-запросом выбирает активные
поездки, у которых с `last_position_at` прошло больше `POSITION_STALE_AFTER`.
Если координат ещё не было, отсчёт идёт от `started_at`. Сначала выбираются
поездки с самой старой отметкой. Обходы выполняются последовательно.

Очередь вмещает `POSITION_QUEUE_SIZE` задач. Поездка не ставится повторно,
пока она уже находится в очереди или обрабатывается. Если очередь заполнена,
новая задача сразу отбрасывается. Сканер пишет `Warn` и увеличивает счётчик
`tripgo.stale_checks{result="dropped"}`.
Сканер при этом продолжает работу. Без свежих координат поездка снова попадёт
в выборку на следующем тике.

При сохранении координаты ожидающая задача отменяется; воркер пропустит её,
если ещё не начал обработку. `POSITION_WORKERS` воркеров отправляют запросы
через `PushService.SendPush` по адресу `PUSH_GRPC_ADDR`. С ЛР4 гейтвей работает
только по gRPC и переиспользует
один gRPC-клиент, а на каждый вызов действует `PUSH_REQUEST_TIMEOUT`. Для учебной
заглушки используется plaintext gRPC. Коды ошибок видны в логах воркера и в
атрибуте `rpc.grpc.status_code` метрики `rpc.client.duration`.

Если устройство не ответило координатой, на следующем тике запрос повторится.

## Архитектура

### Структура

`cmd/service` читает конфигурацию, запускает HTTP и gRPC и завершает сервис по
сигналу. `internal/container` собирает пул, репозитории, транзакционный
менеджер, usecase и транспорты. Само
создание и проверка пула (`pgxpool.NewWithConfig`, `Ping`) вынесены в
`internal/infra/postgres`, чтобы детали PostgreSQL оставались в инфраструктуре.

```
.
├── cmd
│   └── service             # конфиг, запуск, сигнал и graceful shutdown
├── config                  # YAML-конфиг для локального запуска
├── contracts               # OpenAPI, AsyncAPI и protobuf-контракты
├── internal
│   ├── config              # загрузка конфигурации
│   ├── container           # создание и связывание зависимостей
│   ├── domain/trip         # сущность, переходы состояний и ошибки
│   ├── model               # данные между транспортом и юзкейсами
│   ├── worker/positions    # сканер, очередь и воркеры
│   ├── gateway/push        # gRPC-клиент Push Service
│   ├── grpc/trip           # gRPC-методы поездок и стрим координат
│   ├── consumer/tripcommands # обработка команд из Kafka
│   ├── repository/position # хранение координат
│   ├── usecase/trip
│   │   ├── create
│   │   ├── get
│   │   └── finish
│   ├── http
│   │   ├── trip/{create,get,finish}
│   │   ├── domainerror     # перевод ошибок в Problem
│   │   ├── middleware
│   │   ├── router          # адаптер к сгенерированному ServerInterface
│   │   ├── health
│   │   └── ready
│   ├── lib/logger/handlers  # локальный PrettyHandler для slog
│   ├── repository/trip     # SQL поездок, истории и идемпотентности
│   ├── infra
│   │   ├── kafka           # producer, consumer, DLQ и lag
│   │   ├── positionstream  # подписки на сохранённые координаты
│   │   ├── postgres/transaction
│   │   └── telemetry
│   └── generated           # код из OpenAPI и Protobuf
├── migrations
```

Каждый сценарий и каждая ручка имеют свой пакет. Узкие интерфейсы зависимостей
объявлены в их `contract.go`: потребитель задаёт только нужные ему
методы, а реализация репозитория не зависит от пакета юзкейса.
У `health` нет внешних зависимостей, поэтому ему не нужен пустой контракт.
Преобразование результата в `api.Trip` общее для трёх ручек и находится в
`internal/http/trip/convert.go`; входной DTO создаётся в `http/trip/create`.

Зависимости идут от HTTP к юзкейсам, от юзкейсов к домену. Репозиторий и
транспорт не импортируют друг друга. Репозиторий реализует интерфейсы юзкейсов
структурно, без импорта их пакетов. Ни usecase, ни обработчики не создают пул
или репозиторий сами. Запреты импортов проверяет `depguard` в
`.golangci.yml`. Ручки координат подключены к сгенерированному OpenAPI-роутеру.

## Решения

### Уровень изоляции — Read Committed

Менеджер явно открывает транзакции с уровнем PostgreSQL `READ COMMITTED`.
Нужные инварианты обеспечивают ограничения схемы и блокировки строк:

- запрет двух активных поездок — частичный уникальный индекс;
- защита от двойного завершения — `SELECT ... FOR UPDATE`.

Более строгий уровень изоляции для этих операций не требуется; он добавил бы
вероятность ошибок сериализации, которые пришлось бы повторять.

### Менеджер транзакций

`transaction.Manager` (`internal/infra/postgres/transaction/manager.go`) реализует
интерфейсы `txManager` юзкейсов с единственным методом
`Do(ctx, fn func(ctx) error) error`:

- `Do` открывает транзакцию через `pool.BeginTx`, кладёт `pgx.Tx` в `context`
  под приватным ключом и вызывает `fn` с этим контекстом;
- `fn` вернула `nil` — `COMMIT`; вернула ошибку — `ROLLBACK` и ошибка
  пробрасывается наружу; паника — `ROLLBACK` и паника пробрасывается дальше;
- если в контексте уже есть транзакция (вложенный `Do`), `fn` выполняется в ней,
  вторая транзакция не открывается;
- репозиторий получает исполнителя через `transaction.Executor(ctx, pool)`: транзакция из
  контекста, если она есть, иначе пул. Транзакция не передаётся аргументом
  метода, поэтому юзкейсы не знают про `pgx`. Вызов репозитория вне `Do`
  просто выполняется на пуле в автокоммите.

Создание поездки выполняется в одном `Do`: резервирование ключа идемпотентности,
`INSERT` в `trips`, `INSERT` в `trip_status_history` и связывание ключа с поездкой.
Если какая-либо запись падает, откатываются все.
Завершение поездки тоже идёт в одном `Do`: блокировка строки, `UPDATE` и запись
в историю.

### Не больше одной активной поездки на водителя

Правило закреплено в схеме частичным уникальным индексом:

```sql
CREATE UNIQUE INDEX trips_driver_active_uidx ON trips (driver_id) WHERE status = 'active';
```

При конкурентных `create` на одного водителя PostgreSQL пропускает только одну
вставку. Остальные получают ошибку `23505`.

### Защита от двойного завершения

`finish` внутри транзакции читает поездку с `SELECT ... FOR UPDATE`. Второй
параллельный запрос ждёт на блокировке строки и после первого завершения
получает доменную ошибку `ErrTripCompleted`.

### Идемпотентность `POST /api/v1/trips`

Ключи хранятся в таблице `idempotency` (`key`, `body_hash`, `trip_id`,
`created_at`).

Параллельный запрос с тем же ключом блокируется на уникальном ключе, пока первая
транзакция не завершится. Затем он читает запись: хеш совпал — `200` и та же
поездка, не совпал — `409 idempotency_conflict`. Если первая транзакция
откатилась, ключ свободен, и второй запрос создаёт поездку сам.

**Ключ живёт 1 час** (`idempotencyTTL` в `usecase/trip/create`). Просроченный ключ игнорируется при
чтении и удаляется при следующей попытке его занять, после чего его можно
использовать заново.

### Graceful shutdown

По `SIGINT` или `SIGTERM` consumer прекращает чтение новых сообщений, открытые
подписки на координаты закрываются, а gRPC health переходит в `NOT_SERVING`.
HTTP и gRPC завершают активные запросы через `Shutdown` и `GracefulStop`.
До 80% `SHUTDOWN_TIMEOUT` выделяется на ожидание серверов. По истечении этого
времени оставшиеся соединения закрываются принудительно.

Оставшееся время используется для завершения текущей работы consumer,
остановки сканера, обработки очереди воркерами и закрытия клиентов,
OpenTelemetry и пула PostgreSQL. По истечении общего бюджета сервис завершает
работу с ошибкой таймаута.
