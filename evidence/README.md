# Доказательства запуска

Прогон выполнен 27 декабря 2026 года по московскому времени на Apple Silicon с Docker Desktop, локальным Kind v0.29.0, Kubernetes v1.32.5 и Go 1.25.0. Docker VM выделено 2 vCPU и около 2 ГБ RAM. Метки в Prometheus, HPA TSV и файлах фаз даны в UTC. Locust выводит локальное время.

| Файлы | Что можно проверить |
|---|---|
| `01-kind.log` — `05-prometheus.log`, `07-grafana.log` | Создание кластера, размер и загрузку образа, релизы Helm |
| `06-go-tests.log` | Go vet, race detector, матрицу ошибок и метрики прогноза |
| `pilot-*`, `08-hpa.tsv`, `setup-diagnostics.log` | Пилотную калибровку CPU, исправления маршрута и сбора метрик |
| `09-start-state.log`, `10-hpa-500.tsv`, `11-locust-500.log`, `locust-500_*.csv`, `12*-hpa-events-500.log` | Пятиминутный прогон и переходы HPA. Итоговый счётчик берётся из финальной консольной сводки Locust, CSV сохранялся периодически |
| `13-stack.log`, `14-api-redis.log`, `14b-yaml-validation.log` | Готовность pod, Ingress, Helm-чарты, ответы API, параметры Redis и server-side dry run |
| `14c-prometheus.log`, `15*-*.json`, `15c-app-anomalies.log` | Scrape, правило, активное предупреждение и события приложения |
| `16-pprof.log`, `cpu.prof` | Профиль CPU одного Go pod во время Locust |
| `k6-initial/` | Первый прогон k6 с резервом 70 VU. HTTP 202 получен для 98 663 запросов, 337 запланированных итераций пропущены генератором |
| `17-k6-1100.log`, `k6-1100.json`, `17-hpa-1100.tsv`, `18-hpa-events-1100.log` | Пропускную способность, latency, HTTP 202 и масштабирование |
| `19-cache-k6.log`, `cache-k6.json`, `20-cache-summary.log` | Чередующийся A/B-тест чтения одного снимка |
| `21-prometheus-range.json` | Исходные ряды для RPS, p95, аномалий, HPA, alert и состояния целей |
| `22-versions-validation.log`, `23-http-availability.csv` | Версии, promtool check config и независимая HTTP-проба под нагрузкой |

[Снимки](screens/) содержат реальные страницы Grafana, Prometheus и Alertmanager и снимки отображённых фрагментов неизменённых журналов команд. Отчёт включает их уменьшенные копии. Для чтения полного вывода используйте [сырые журналы](logs/).
