# MinimalDerma — Lazer Epilasyon & Güzellik Salonu Yönetim Sistemi (Online SaaS & Offline Masaüstü)

Tek binary içinde HTTP REST API (`go-chi/chi/v5`) ve goroutine tabanlı arka plan worker/zamanlayıcı (`SELECT ... FOR UPDATE SKIP LOCKED`) çalıştıran, yüksek performanslı, düşük maliyetli (Redis/SMS bağımsız) çok kiracılı randevu ve bildirim sistemi.

## Mimari Özellikler
- **Modüler Monolit (Tek Binary):** HTTP API + PostgreSQL tabanlı dayanıklı iş kuyruğu worker havuzu + 5 dakikalık otomatik hatırlatma zamanlayıcısı aynı süreçte çalışır ve `SIGINT`/`SIGTERM` ile güvenli şekilde kapanır.
- **Çok Kiracılı İzolasyon (PostgreSQL RLS):** Tüm iş tablolarında `tenant_id UUID NOT NULL` ve zorunlu PostgreSQL Row-Level Security politikaları bulunur. Her kiracı transaction'ı `SELECT set_config('app.current_tenant_id', $1, true)` (`SET LOCAL`) ile açılır.
- **AES-256-GCM Token Şifreleme:** Salonlara ait Meta WhatsApp Access Token bilgileri veritabanında `tenant_id` AAD'sine bağlı AES-256-GCM ile şifrelenerek (`access_token_encrypted`) saklanır.
- **Çakışma Önleme (Double-Booking Lock):** `[start_at, end_at + buffer_min)` aralığı hem `staff_or_rooms` + `appointments` üzerinde `FOR UPDATE` satır kilidi hem de PostgreSQL `EXCLUDE USING gist` kısıtı ile korunur.
- **Atomik Paket Seans Takibi:** Randevu `completed` yapıldığında bağlı paketin `remaining_sessions` değeri aynı transaction içinde atomik olarak 1 düşürülür.
- **WhatsApp Cloud API + E-posta Yedek Kanalı:** SMS kullanılmaz. Birincil kanal Meta WhatsApp Business Cloud API (`CONFIRM_APT:<id>` / `CANCEL_APT:<id>` interaktif butonlu Utility şablonu + `X-Hub-Signature-256` HMAC webhook doğrulaması). WhatsApp izni olmayan veya teslimatı başarısız olan müşteriler için `email_opt_in = true` ise otomatik SMTP/REST e-posta fallback tetiklenir.

## Hızlı Başlangıç

```bash
# 1. PostgreSQL başlat (non-superuser 'salon_app' rolü ve tüm migration'lar otomatik yüklenir)
docker compose up -d
# (Podman ile: podman compose up -d)

# 2. Ortam değişkenlerini hazırla
cp .env.example .env
set -a && source .env && set +a

# 3. Derle ve test et
go build ./...
go test -v ./...

# 4. PostgreSQL entegrasyon testlerini çalıştır (RLS, eşzamanlı çakışma, paket düşümü)
TEST_DATABASE_URL="$DATABASE_URL" go test -v ./...

# 5. Sunucuyu başlat
go run ./cmd/api
```

## Temel Uç Noktalar
- `GET /healthz` — Veritabanı bağlantısı sağlık kontrolü
- `GET /webhooks/whatsapp` — Meta `hub.challenge` doğrulaması
- `POST /webhooks/whatsapp` — HMAC-SHA256 doğrulamalı iki yönlü onay/iptal ve teslimat durum webhook'u
- `POST /api/v1/auth/register-tenant` — Yeni salon + `salon_owner` kaydı
- `POST /api/v1/auth/login` — JWT giriş
- `POST /api/v1/users` — Salon personeli ekleme (`salon_owner`)
- `PUT/GET /api/v1/settings/whatsapp` — Şifreli WhatsApp Cloud API yapılandırması (`salon_owner`)
- `POST/GET /api/v1/customers`, `GET /api/v1/customers/{id}` — Müşteri yönetimi
- `POST/GET /api/v1/services` — Hizmetler (`duration_min`, `buffer_min`, `price`)
- `POST/GET /api/v1/resources` — Uzmanlar, cihazlar ve odalar (`staff_or_rooms`)
- `POST/GET /api/v1/packages` — Çok seanslı paketler
- `POST/GET /api/v1/appointments`, `GET/PATCH /api/v1/appointments/{id}`, `PATCH /api/v1/appointments/{id}/status` — Randevu oluşturma, yeniden planlama ve durum güncelleme
