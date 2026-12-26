# Потоковая аналитика на Go в Kubernetes

Учебный стенд для приёма телеметрии. Go анализирует RPS на скользящем окне, Redis хранит общий снимок, Kubernetes масштабирует HTTP-обработчики по CPU.

## Запуск стенда

Понадобятся Docker, Kind, kubectl и Helm 3. Версии прогона и журналы зафиксированы в [evidence](evidence/README.md). В исходной рабочей папке локальные бинарники доступны через `export PATH="$PWD/.tools:$PWD/.tools/go/bin:$PATH"`.

```bash
./deploy/up.sh
kubectl --context kind-telemetry-lab -n telemetry get pods,svc,ingress,hpa
./load/smoke.sh
```

Скрипт создаёт одноузловой Kind, собирает и загружает локальный образ, подключает Metrics Server и устанавливает Helm-релизы Redis, NGINX, Prometheus и Grafana. Для HPA существует отдельный API Metrics Server. Проверка TLS сертификата kubelet отключена только в конфигурации локального Kind. Redis запускается одним StatefulSet из Helm-чарта Bitnami. Пароль создаётся в Kubernetes Secret при первом запуске. Чарт использует доступный образ bitnamilegacy, а Redis хранит данные в памяти с `maxmemory 32mb` и `allkeys-lru`.

### HTTP API

| Метод | Путь | Результат |
|---|---|---|
| POST | `/metrics` | Принимает `timestamp` (RFC 3339), `cpu` (0…100), `rps` (0…10⁹). HTTP 202 содержит результат анализа |
| GET | `/metrics` | Метрики Prometheus |
| GET | `/analyze` | Последний опубликованный снимок из Redis. HTTP 404 до первого события |
| GET | `/analyze?mode=raw` | Пересчёт ответа по исходному снимку для эксперимента с кэшем |
| GET | `/healthz`, `/readyz` | Внутренние проверки Kubernetes |

```bash
curl -fsS -H 'Host: telemetry.localhost' -H 'Content-Type: application/json' \
  --data "{\"timestamp\":\"$(date -u +%FT%TZ)\",\"cpu\":36.5,\"rps\":510}" \
  http://127.0.0.1:18080/metrics

curl -fsS -H 'Host: telemetry.localhost' http://127.0.0.1:18080/analyze
```

Один worker на pod владеет кольцевым буфером. HTTP-обработчики передают наблюдения по каналу из 128 элементов. При заполнении очереди сервис возвращает HTTP 503. Порядок событий определяется поступлением в worker. Прогноз использует среднее 50 **предыдущих** значений RPS. При `|z| > 2` выставляется признак аномалии. У первых 50 событий `baseline_ready=false`. При нулевой дисперсии любое отличие от среднего считается аномалией, а `z_score=null`. CPU сглаживается на том же окне и доступен в `mean_cpu`.

Окна принадлежат pod и прогреваются при добавлении реплик. Один Redis Hash содержит результат и его исходное окно. Один `HSET` публикует оба поля атомарно. Последним считается снимок последней записи в Redis. Поля `pod` и `sequence` позволяют проследить источник. Значение `rps` во входном JSON описывает источник телеметрии. Пропускная способность стенда измеряется счётчиком реально принятых HTTP-запросов.

## Наблюдаемость

В отдельных терминалах:

```bash
kubectl --context kind-telemetry-lab -n monitoring port-forward svc/telemetry-prometheus-server 19090:80
kubectl --context kind-telemetry-lab -n monitoring port-forward svc/telemetry-grafana 13000:80
kubectl --context kind-telemetry-lab -n monitoring port-forward svc/telemetry-prometheus-alertmanager 19093:9093
```

- Grafana открывается на [localhost:13000](http://127.0.0.1:13000). В папке **Telemetry Lab** три дашборда. «Поток и задержка» отображает частоту POST и квантили latency, «Аномалии потока» показывает долю аномалий и историю предупреждения, «Масштабирование HPA» отображает реплики и CPU.
- Prometheus собирает метрики с каждого endpoint через EndpointSlice с интервалом 5 секунд. [Цели сбора](http://127.0.0.1:19090/targets) и [правила](http://127.0.0.1:19090/rules).
- `TelemetryAnomalyBurst` срабатывает после 15 секунд превышения 5 аномалий/мин по окну 1 минута. [Alertmanager](http://127.0.0.1:19093/#/alerts) показывает активные предупреждения. Получатель `lab-ui` предназначен для просмотра в интерфейсе стенда.
- Отладочный HTTP-сервер слушает loopback внутри pod. Для pprof под нагрузкой перенаправьте его порт через kubectl.

```bash
kubectl --context kind-telemetry-lab -n telemetry port-forward deploy/telemetry 16060:6060
# В другом терминале, во время генерации POST
curl -fsS 'http://127.0.0.1:16060/debug/pprof/profile?seconds=30' -o cpu.prof
go tool pprof -top -nodecount=12 cpu.prof
```

## Воспроизведение измерений

```bash
go version
go vet ./...
go test -count=1 -race -v ./...

python3 -m venv .venv
.venv/bin/pip install locust==2.32.10
mkdir -p run

# Запустите в отдельном терминале и остановите после серии испытаний
./load/watch-hpa.sh > run/hpa.tsv

# Номинально 500 запросов/с: 50 пользователей по 10 запросов/с
.venv/bin/locust -f load/locustfile.py --headless -H http://127.0.0.1:18080 \
  -u 50 -r 100 --run-time 5m5s --csv run/locust-500

# Номинально 1 100 запросов/с: открытый профиль нагрузки, 90 секунд
k6 run --summary-export run/k6-1100.json load/stream.js
# Параллельная независимая проверка доступности во время k6
python3 load/probe.py --seconds 90 > run/http-availability.csv

# После POST-прогонов и восстановления 2 реплик, при выключенном потоке записи
k6 run --summary-export run/cache-k6.json load/cache.js
sleep 7
python3 load/cache-summary.py run/cache-k6.json
```

Профиль прогноза проверяется на размеченном синтетическом ряду. Успех прогноза означает относительную ошибку не более 10% на штатных наблюдениях. Классификация оценивается по accuracy, precision, recall и FPR отдельно. Синтетический ряд воспроизводится из фиксированного seed. Эксперимент с кэшем чередует одинаковое число запросов с готовым отчётом и с пересчётом того же снимка. Оба режима обращаются к Redis. Снижение задержки оценивается для HTTP-клиента и отдельно для Go handler.

Для остановки стенда с удалением его контейнера и временных данных выполните `kind delete cluster --name telemetry-lab`.

## Результаты прогона

| Измерение | Результат |
|---|---|
| Locust, 5 мин 5 с | 152 371 запрос, 499,94 RPS, p95 18 мс, 0 ошибок |
| k6, 90 с | 98 992 HTTP 202, 1 099,91 принятых событий/с, p95 6,09 мс, 9 EOF, 0 пропущенных итераций |
| Доступность во время k6 | 90 из 90 независимых GET /analyze получили HTTP 200 |
| HPA под 500 RPS | 2 → 3 → 4 → 5 готовых реплик |
| Синтетическая оценка | 97,73% accuracy, 2,30% FPR, 100% recall |
| A/B кэша | Средняя задержка Go handler снизилась на 24,9%, средняя задержка клиента через Ingress — на 3,2% |

## Исходники и сдача

- [Go HTTP API](main.go), [окно и z-score](stats.go), [тесты](stats_test.go).
- [Манифест Kubernetes](deploy/app.yaml), [Helm values и дашборды](deploy/).
- [Сценарии нагрузки](load/), [снимки и сырые данные](evidence/README.md).
- [Отчёт и презентация](output/pdf/). Автономная копия репозитория и PDF доступны в [релизе v1.0.0](https://github.com/na0mint/telemetry-lab/releases/tag/v1.0.0). Для клонирования скачанного пакета используйте `git clone telemetry-lab.bundle`.

## Документация

- [Kind Quick Start](https://kind.sigs.k8s.io/docs/user/quick-start/) и [Kubernetes HPA](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/).
- [F5 NGINX Ingress Controller](https://docs.f5.com/nginx-ingress-controller/install/helm/) и [Helm-чарт Redis](https://github.com/bitnami/charts/tree/main/bitnami/redis).
- [Параметры вытеснения Redis](https://redis.io/docs/latest/develop/reference/eviction/) и [профилирование Go](https://go.dev/blog/pprof).
- [Правила Prometheus](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/) и [provisioning Grafana](https://grafana.com/docs/grafana/latest/administration/provisioning/).
- [Сценарии Locust](https://docs.locust.io/en/stable/writing-a-locustfile.html) и [открытая модель нагрузки k6](https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/).
