
# LAN Pasteboard

A lightweight self-hosted shared clipboard for your local network.

## Features

- Shared browser interface
- Persistent SQLite storage
- Live updates using Server-Sent Events
- Remembered hostname labels
- Multiline text support
- One-click copy
- Search submissions
- Delete individual submissions
- Clear all submissions
- Docker deployment

## Requirements

- Docker Engine
- Docker Compose plugin

## Installation

Clone or copy the project onto your Docker host.

Create the database directory:

```bash
mkdir -p data
```

The container runs as UID/GID 1000 by default.
Make sure the directory is writable:

```bash
sudo chown -R 1000:1000 data
```

Start the application:

```bash
docker compose up -d --build
```

Open:

http://YOUR_SERVER_IP:8080

## Configuration

| Variable | Default | Description |
|---|---|---|
| DB_PATH | /data/pasteboard.db | SQLite database |
| LISTEN_ADDR | :8080 | HTTP listen address |
| MAX_SUBMISSION_BYTES | 1048576 | Maximum submission size |
| INITIAL_PAGE_SIZE | 500 | Number of entries initially loaded |
| PUID | 1000 | Container user ID |
| PGID | 1000 | Container group ID |

## Reverse proxy

The application listens on port 8080.

You can proxy it through Traefik using an HTTP service.

Keep access restricted to your LAN.

## Storage

All submissions are stored in:

./data/pasteboard.db

The database persists when the container is recreated.

Back up the data directory.

## Security

This application intentionally has no authentication.

Anyone who can access the application can:

- View submissions
- Create submissions
- Delete submissions
- Clear all submissions

Do not expose it to the public internet.

All submitted content is displayed as plain text.
