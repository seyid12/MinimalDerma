# Production Kurulum Rehberi (Linux VDS — Ubuntu 24.04 / Debian 12 / Fedora)

Bu rehber projeyi tek bir Linux VDS üzerinde **otomatik Let's Encrypt HTTPS**, **PostgreSQL RLS**, **otomatik migration** ve **günlük yedekleme** ile canlıya almak için hazırlanmıştır.

---

## Ön Hazırlık
1. Alan adınızda (`salon.alanadiniz.com`) sunucu IP'sine işaret eden bir **A kaydı** açın.
2. Sunucu güvenlik duvarında (`ufw` veya `firewalld`) **sadece `22`, `80` ve `443`** portlarını açın (`5432` ve `8080` dış dünyaya kapalı kalmalı).
3. `.env` için güçlü gizli anahtarlar üretin:
   ```bash
   openssl rand -base64 48   # -> JWT_SECRET
   openssl rand -hex 32      # -> TOKEN_ENCRYPTION_KEY_HEX (MUTLAKA GÜVENLİ YEDEKLEYİN!)
   openssl rand -hex 24      # -> WHATSAPP_WEBHOOK_VERIFY_TOKEN
   openssl rand -hex 24      # -> METRICS_TOKEN
   ```

---

## Seçenek A — Docker Compose + Caddy (Önerilen, 5 Dakika)
```bash
cp .env.example .env
nano .env
# DOMAIN=salon.alanadiniz.com
# POSTGRES_ADMIN_PASSWORD=<güçlü_şifre>
# APP_DB_PASSWORD=<güçlü_şifre>
# JWT_SECRET, TOKEN_ENCRYPTION_KEY_HEX, WHATSAPP_APP_SECRET, EMAIL_* değerlerini doldurun

# İlk kurulumda salon_app şifresini docker/postgres/init-app-role.sql ile uyumlu yapın,
# ardından tüm servisleri ayağa kaldırın (migration + HTTPS otomatik):
docker compose -f docker-compose.prod.yml up -d --build

# Sağlık kontrolü:
curl -s https://salon.alanadiniz.com/healthz
```

---

## Seçenek B — Doğrudan Tek Binary + `systemd` + Caddy (Bare-Metal Linux VDS)
```bash
# 1. Tek binary derle
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o salon-api ./cmd/api

# 2. Sistem kullanıcısı ve dizinleri hazırla
sudo useradd --system --no-create-home --shell /usr/sbin/nologin salon
sudo mkdir -p /opt/salon-saas /etc/salon-saas
sudo cp salon-api /opt/salon-saas/salon-api
sudo cp .env /etc/salon-saas/salon-api.env
sudo chmod 600 /etc/salon-saas/salon-api.env
sudo chown -R salon:salon /opt/salon-saas /etc/salon-saas

# 3. systemd servisini etkinleştir
sudo cp deploy/salon-api.service /etc/systemd/system/salon-api.service
sudo systemctl daemon-reload
sudo systemctl enable --now salon-api
sudo journalctl -u salon-api -f
```
Caddy yapılandırmasında (`reverse_proxy 127.0.0.1:8080`) alan adınızı bağlayın.

---

## Günlük Otomatik Veritabanı Yedeği (Cron)
```bash
chmod +x deploy/backup_postgres.sh
# Her gece 03:15'te yedek al (isteğe bağlı BACKUP_GPG_PASSPHRASE + BACKUP_RCLONE_REMOTE ile R2/S3'e şifreli gönderim):
(crontab -l 2>/dev/null; echo "15 3 * * * /opt/salon-saas/deploy/backup_postgres.sh >> /var/log/salon-backup.log 2>&1") | crontab -
```

## Meta WhatsApp Webhook Ayarı
Meta Developer Console → WhatsApp → Configuration:
- **Callback URL:** `https://salon.alanadiniz.com/webhooks/whatsapp`
- **Verify Token:** `.env` içindeki `WHATSAPP_WEBHOOK_VERIFY_TOKEN`
- **Webhook Fields:** `messages`
