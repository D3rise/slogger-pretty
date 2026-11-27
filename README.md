# slogger-pretty

Pipe-фильтр для JSON-логов `nestjs-slogger`: превращает их в читаемые цветные строки.
Строки не в формате slogger выводятся без изменений (байт-в-байт).

```
npm run start:dev | slogger-pretty
kubectl logs -f deploy/my-service | slogger-pretty -level warn
docker compose logs -f api | slogger-pretty        # префикс "api-1 | " сохраняется
```

Было:

```
{"type":"info","name":"info","data":{"code":"application_shutdown_hook_end","message":"onApplicationShutdown ended","context":"SloggerModule"},"module":"my-service",...,"date":"2026-11-27T06:50:31.850Z"}
```

Стало:

```
2026-11-27 09:50:31.850 INFO  [SloggerModule] onApplicationShutdown ended (application_shutdown_hook_end)
```

Формат: `время УРОВЕНЬ [context] message (code) прочие=поля`. Многострочные значения (например `stack`) печатаются блоком под строкой.

## Флаги

| Флаг | Описание |
|------|----------|
| `-meta` | показать `module`, `module_name`, `env`, `market`, `instance`, `mask` |
| `-ignore-metrics` | скрыть debug-записи statsd-клиента о записи метрик (`name=statsd`, `data.method` = `writeTime`, `writeGauge`, `writeGaugeDelta`, `increment`, `decrement`, `getStartedTimer.send`, `getGroupTimer.finish`). Warn/error от statsd остаются |
| `-utc` | время в UTC вместо локального |
| `-level <lvl>` | минимальный уровень: `trace`, `debug`, `info`, `warn`, `error`, `fatal` (не-slogger строки показываются всегда) |
| `-color` | принудительно включить цвет (также `FORCE_COLOR=1`) |
| `-no-color` | выключить цвет (также `NO_COLOR=1`) |
| `-version` | показать версию |

По умолчанию цвет включается, только если stdout — терминал.

## Установка

```
go install github.com/D3rise/slogger-pretty@latest
```

Бинарник попадёт в `$(go env GOPATH)/bin` — эта директория должна быть в `PATH`. Нужен Go 1.21+.

## Сборка из исходников

```
go build -o slogger-pretty .
go test ./...
```

Зависимостей нет, только stdlib.
