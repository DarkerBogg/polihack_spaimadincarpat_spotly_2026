-- Migration 003: index for searching partner locations by city.
--
-- The Spotly app lets users type a city instead of sharing their position
-- (GET /v1/locations?city=Cluj-Napoca). The city column holds the locality
-- name from the map data (Geoapify / OpenStreetMap); the default utf8mb4 collation already compares it
-- case- and accent-insensitively, so "cluj-napoca" finds "Cluj-Napoca".
USE app_demo;

ALTER TABLE businesses
    ADD INDEX idx_businesses_city (city);
