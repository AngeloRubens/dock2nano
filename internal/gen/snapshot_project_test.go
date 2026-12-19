package gen

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

const threeServices = `name: shop
services:
  web:
    image: web:1
    ports:
      - "8080:80"
      - "5353:53/udp"
      - "9000:9000/tcp"
    volumes:
      - data:/var/lib/web
      - cache:/cache
    depends_on:
      - db
      - cache
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost/"]
      interval: 5s
      retries: 3
    env_file: web.env
    environment:
      MODE: prod
    networks: [front, back]
    deploy:
      replicas: 2
  cache:
    image: cache:1
    ports:
      - "6379:6379"
      - "6380:6380/udp"
  db:
    image: db:1
    ports:
      - "5432:5432"
      - "5433:5433/udp"
    volumes:
      - pg:/var/lib/pg
    depends_on:
      - cache
    networks: [back]
volumes:
  data: {}
  cache: {}
  pg: {}
networks:
  front: {}
  back: {}
`

// The same project as the snapshot of convert in cmd, given to Generate with one observation each.
func TestSnapshotThreeServices(t *testing.T) {
	p, err := compose.Parse([]byte(threeServices))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{files: map[string]string{"/work/app/web.env": "FROM_FILE=1\nMODE=dev\n"}}
	in := newInput(f, p.Services...)
	in.Project = p
	snapGen(t, "project-three-services", in)
}
