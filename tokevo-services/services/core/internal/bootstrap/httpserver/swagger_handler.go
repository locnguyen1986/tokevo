package httpserver

import (
	"encoding/json"
	"io/ioutil"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

func ServeCombinedSwagger() gin.HandlerFunc {
	return func(c *gin.Context) {
		combinedPath := filepath.Join(".", "docs", "swagger", "swagger-combined.json")

		if _, err := os.Stat(combinedPath); err == nil {
			data, err := ioutil.ReadFile(combinedPath)
			if err != nil {
				log.Error().Err(err).Msg("Failed to read combined swagger")
				c.JSON(500, gin.H{"error": "Failed to load API documentation"})
				return
			}

			var spec map[string]interface{}
			if err := json.Unmarshal(data, &spec); err != nil {
				log.Error().Err(err).Msg("Failed to parse combined swagger")
				c.JSON(500, gin.H{"error": "Failed to parse API documentation"})
				return
			}

			c.JSON(200, spec)
		} else {
			docPath := filepath.Join(".", "docs", "swagger", "swagger.json")
			data, err := ioutil.ReadFile(docPath)
			if err != nil {
				log.Error().Err(err).Msg("Failed to read swagger")
				c.JSON(500, gin.H{"error": "Failed to load API documentation"})
				return
			}

			var spec map[string]interface{}
			if err := json.Unmarshal(data, &spec); err != nil {
				log.Error().Err(err).Msg("Failed to parse swagger")
				c.JSON(500, gin.H{"error": "Failed to parse API documentation"})
				return
			}

			c.JSON(200, spec)
		}
	}
}
