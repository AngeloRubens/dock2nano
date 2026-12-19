package cmd

import "testing"

// A project of three services: ports of both protocols, named volumes, depends_on in an order that is
// not the order of the file, a healthcheck with options, env_file, networks and replicas. The scenarios
// with one service cannot see the order of the items of the report, the order of the packages or the
// way in which the ports are told apart.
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

func TestSnapshotThreeServices(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"default", nil},
		{"only web", []string{"--service", "web"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.write("compose.yaml", threeServices)
			h.write("web.env", "FROM_FILE=1\nMODE=dev\n")
			h.haveAll("web:1", "cache:1", "db:1")
			h.snapshot(t, "project-three-services-"+slug(tc.name), 0, append([]string{"convert"}, tc.args...), nil)
		})
	}
}
