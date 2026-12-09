package handlers

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// OSM tiles are loaded by the map from this server (/osm-tiles/{z}/{x}/{y}.png)
// so the browser does not call OpenStreetMap directly.
const osmTileUpstream = "https://tile.openstreetmap.org"

var osmTileClient = &http.Client{Timeout: 15 * time.Second}

// OSMTile proxies one map tile. z, x and y must be the path numbers; y may
// include the .png suffix the map asks for.
func OSMTile(c *fiber.Ctx) error {
	z, x, y, ok := osmTileCoords(c.Params("z"), c.Params("x"), c.Params("y"))
	if !ok {
		return c.SendStatus(fiber.StatusNotFound)
	}
	upstream, err := http.NewRequestWithContext(c.UserContext(), http.MethodGet, osmTileUpstream+"/"+z+"/"+x+"/"+y+".png", nil)
	if err != nil {
		return c.SendStatus(fiber.StatusBadGateway)
	}
	upstream.Header.Set("User-Agent", "Automax/1.0 (incident map)")
	resp, err := osmTileClient.Do(upstream)
	if err != nil {
		return c.SendStatus(fiber.StatusBadGateway)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return c.SendStatus(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return c.SendStatus(fiber.StatusBadGateway)
	}
	c.Set("Content-Type", "image/png")
	c.Set("Cache-Control", "public, max-age=86400")
	return c.Send(body)
}

func osmTileCoords(zRaw, xRaw, yRaw string) (z, x, y string, ok bool) {
	yRaw = strings.TrimSuffix(yRaw, ".png")
	zi, errZ := strconv.Atoi(zRaw)
	xi, errX := strconv.Atoi(xRaw)
	yi, errY := strconv.Atoi(yRaw)
	if errZ != nil || errX != nil || errY != nil || zi < 0 || zi > 19 || xi < 0 || yi < 0 {
		return "", "", "", false
	}
	return zRaw, xRaw, yRaw, true
}
