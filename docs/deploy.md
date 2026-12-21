# Deploying LeaveBy

LeaveBy runs as two containers on one small virtual machine: Postgres and the
bot (`docker-compose.yml`). The bot fetches its updates from Telegram, so the
machine needs no open ports except SSH. These steps use Oracle Cloud's Always
Free tier. Any Linux machine with Docker works the same way from step 3.

## 1. Create the machine (once)

1. Sign up at [cloud.oracle.com](https://cloud.oracle.com/). Choose **Singapore** as the home region: it cannot be changed later, and Always Free machines run only in the home region. A card is needed to verify the account. Always Free resources are not charged.
2. **Compute → Instances → Create instance**:
   - **Image:** Canonical Ubuntu 24.04.
   - **Shape:** Ampere `VM.Standard.A1.Flex` with 1 OCPU and 6 GB of memory. The free allowance is 4 OCPUs and 24 GB in total. The 1 GB AMD micro shape also works, but it is slow to build on.
   - **SSH keys:** upload your public key, e.g. `~/.ssh/id_ed25519.pub`.
   - Keep the default network with a public IP. No ingress rules beyond SSH are needed.

   "Out of capacity" for A1 is common: try another availability domain, or try again later.
3. **Avoid idle reclamation.** Oracle may reclaim an Always Free machine that stays idle for 7 days, and a quiet bot is idle. To prevent this, upgrade the account to **Pay As You Go** (Billing → Upgrade). Always Free resources stay free, and Oracle stops reclaiming them. Set a budget alert at $1 to catch any mistake.

## 2. Prepare it (once)

```sh
ssh ubuntu@<public-ip>
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker ubuntu
exit                                  # log in again so the group applies
ssh ubuntu@<public-ip>
git clone https://github.com/jiahw4ng/leaveby.git
cd leaveby
```

## 3. Secrets (once)

Production should have its own Telegram bot (BotFather → `/newbot`). Two
programs polling with one token take each other's updates, so `make bot` on
a laptop would break the live bot.

Create `~/leaveby/.env` on the machine, with `chmod 600 .env`:

```sh
DB_PASSWORD=<a new, long password>
TELEGRAM_BOT_TOKEN=<the production bot's token>
GOOGLE_MAPS_API_KEY=<key>
LTA_ACCOUNT_KEY=<key>
ONEMAP_EMAIL=<email>
ONEMAP_PASSWORD=<password>
LOG_LEVEL=info
```

For the optional route map, see [Route map](#route-map-optional).

`DATABASE_URL` is not needed here: `docker-compose.yml` sets it, and passes
the password as `PGPASSWORD`, so it needs no URL encoding. Postgres takes
`DB_PASSWORD` on its first start only. To change the password later, change it
in Postgres as well.

Optionally, in Google Cloud, restrict the Maps API key to the machine's public IP.

## 4. Start

```sh
docker compose up -d --build
docker compose logs -f app            # expect "migration applied" on the first start, then "bot started"
```

Both containers restart by themselves after a crash or a reboot.

## Updating

```sh
cd ~/leaveby && git pull && docker compose up -d --build
```

Compose stops the old bot container before starting the new one, so two
copies never poll at once. Migrations run when the bot starts.

## Route map (optional)

The route map is a Telegram Mini App: a **🗺 Map** button on a chosen route
opens a Google map of it inside Telegram. The bot serves the page itself, on
port 8080. Telegram opens only `https://` pages, so it needs a domain name
and something in front that holds a certificate. Without `MAP_URL` the bot
runs as before, with no button and nothing listening.

1. **Domain:** point a name, e.g. `leaveby.example.com`, at the machine's
   public IP with an A record.
2. **Browser key:** in Google Cloud, enable the **Maps JavaScript API** and
   create a second API key. Restrict it to **Websites**,
   `https://leaveby.example.com/*`, and to the Maps JavaScript API only.
   Anyone who opens the map can read this key; the restriction stops it
   being used elsewhere. Map loads are billed separately from routing.
3. **Polylines:** turning the map on also asks the Routes API for each
   step's line. Check on the Routes API billing page whether that moves
   requests above the Essentials SKU.
4. **HTTPS:** install Caddy, which gets and renews a certificate by itself:

   ```sh
   sudo apt install -y caddy
   echo 'leaveby.example.com {
       reverse_proxy 127.0.0.1:8080
   }' | sudo tee /etc/caddy/Caddyfile
   sudo systemctl reload caddy
   ```

   Open ports 80 and 443: in Oracle Cloud, add ingress rules to the
   subnet's security list, and on Oracle's Ubuntu images also in iptables
   (`sudo iptables -I INPUT 6 -p tcp -m multiport --dports 80,443 -j ACCEPT`,
   then `sudo netfilter-persistent save`). A Cloudflare Tunnel to
   `http://127.0.0.1:8080` works instead and needs no open ports.
5. **Settings:** add to `.env`, then `docker compose up -d`:

   ```sh
   MAP_URL=https://leaveby.example.com
   GOOGLE_MAPS_BROWSER_KEY=<the browser key>
   ```

Check it with `curl https://leaveby.example.com/healthz`, which answers
`ok`. Opening `/map` in a browser shows "Open this map from the Map button":
the route is served only to Telegram's signed launch data.

## Looking at the data

The database listens on `127.0.0.1:5434` on the machine only. Reach it from a
laptop through SSH:

```sh
ssh -N -L 5434:127.0.0.1:5434 ubuntu@<public-ip>
```

Then connect DBeaver to `localhost:5434` as before, with the server's
`DB_PASSWORD`. Stop the local `make db` first, or use another local port:
`-L 5435:127.0.0.1:5434`.

## Backups

The data lives in the `pgdata` volume on the machine's disk. To make a dump:

```sh
docker compose exec -T db pg_dump -U leaveby leaveby | gzip > ~/leaveby-$(date +%F).sql.gz
```

To make one daily at 04:00, keeping 14 days, add this with `crontab -e`:

```
0 4 * * * cd ~/leaveby && docker compose exec -T db pg_dump -U leaveby leaveby | gzip > ~/backups/leaveby-$(date +\%F).sql.gz && find ~/backups -name 'leaveby-*' -mtime +14 -delete
```

Run `mkdir ~/backups` first. Copy a dump off the machine now and then: `scp ubuntu@<public-ip>:backups/* .`
