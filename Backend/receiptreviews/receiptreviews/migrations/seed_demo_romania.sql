-- =============================================================================
-- seed_demo_romania.sql: DEMO DATA for local development, not a migration.
--
-- Adds 30 real, well-known places to eat and drink in six Romanian cities
-- and makes them active partners until 2027-12-31, so they show up in the
-- app. Names and street addresses were checked against public listings in
-- December 2026; coordinates are approximate (within roughly 100-200 m),
-- which is plenty for "near me" and city search.
--
-- These businesses are NOT actual Spotly partners. Use this data only for
-- local testing; don't publish them as partners without their agreement.
--
-- Run after migrations 001-003:
--     mariadb -u root -p -e "source migrations/seed_demo_romania.sql"
--
-- Safe to run again: it first removes the previous demo rows (marked with
-- registration_id 'DEMOSEED'), including the invented places from the
-- earlier version of this file. Don't run it against production data.
-- =============================================================================
USE app_demo;

-- Remove earlier demo rows. partners and business_rating_cache rows cascade.
-- Demo places that already have receipts are kept (their reviews are real
-- records); they are simply re-added as partners below if still present.
DELETE b FROM businesses b
 WHERE b.registration_id = 'DEMOSEED'
   AND NOT EXISTS (SELECT 1 FROM receipts r WHERE r.business_id = b.business_id);

-- The demo places, staged in a temporary table so re-runs only add what is
-- missing (a kept place with receipts is not inserted twice).
CREATE TEMPORARY TABLE demo_places (
    business_name   VARCHAR(150) NOT NULL,
    country_code    CHAR(2)      NOT NULL,
    registration_id VARCHAR(50)  NOT NULL,
    city            VARCHAR(100) NOT NULL,
    address         VARCHAR(255) NOT NULL,
    geo             POINT        NOT NULL,
    time_zone       VARCHAR(64)  NOT NULL
);

-- POINT(longitude, latitude)
INSERT INTO demo_places
    (business_name, country_code, registration_id, city, address, geo, time_zone)
VALUES
    -- București
    ('Caru'' cu Bere',          'RO', 'DEMOSEED', 'București', 'Strada Stavropoleos 5, București',                 POINT(26.0981, 44.4320), 'Europe/Bucharest'),
    ('Lacrimi și Sfinți',       'RO', 'DEMOSEED', 'București', 'Strada Șepcari 16, București',                     POINT(26.1007, 44.4309), 'Europe/Bucharest'),
    ('Hanu'' lui Manuc',        'RO', 'DEMOSEED', 'București', 'Strada Franceză 62-64, București',                 POINT(26.1018, 44.4303), 'Europe/Bucharest'),
    ('Café Verona',             'RO', 'DEMOSEED', 'București', 'Strada Pictor Arthur Verona 13-15, București',     POINT(26.0988, 44.4448), 'Europe/Bucharest'),
    ('Casa Doina',              'RO', 'DEMOSEED', 'București', 'Șoseaua Pavel D. Kiseleff 4, București',           POINT(26.0830, 44.4555), 'Europe/Bucharest'),
    ('Origo',                   'RO', 'DEMOSEED', 'București', 'Strada Lipscani 9, București',                     POINT(26.0977, 44.4318), 'Europe/Bucharest'),

    -- Cluj-Napoca
    ('Roata',                   'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Alexandru Ciurea 6, Cluj-Napoca',         POINT(23.5990, 46.7712), 'Europe/Bucharest'),
    ('Samsara Foodhouse',       'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Cardinal Iuliu Hossu 3, Cluj-Napoca',     POINT(23.5900, 46.7735), 'Europe/Bucharest'),
    ('Casa Boema',              'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Iuliu Maniu 34, Cluj-Napoca',             POINT(23.5845, 46.7700), 'Europe/Bucharest'),
    ('Olivo Caffe',             'RO', 'DEMOSEED', 'Cluj-Napoca', 'Bulevardul Eroilor 7, Cluj-Napoca',              POINT(23.5915, 46.7700), 'Europe/Bucharest'),
    ('Roots',                   'RO', 'DEMOSEED', 'Cluj-Napoca', 'Bulevardul Eroilor 4, Cluj-Napoca',              POINT(23.5910, 46.7697), 'Europe/Bucharest'),
    ('Zama',                    'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Napoca 16, Cluj-Napoca',                  POINT(23.5875, 46.7685), 'Europe/Bucharest'),
    ('Toulouse Café-Brasserie', 'RO', 'DEMOSEED', 'Cluj-Napoca', 'Piața Unirii 12, Cluj-Napoca',                   POINT(23.5893, 46.7690), 'Europe/Bucharest'),
    ('Euphoria Biergarten',     'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Cardinal Iuliu Hossu 25, Cluj-Napoca',    POINT(23.5905, 46.7748), 'Europe/Bucharest'),

    -- Brașov
    ('Sergiana',                'RO', 'DEMOSEED', 'Brașov', 'Strada Mureșenilor 28, Brașov',                       POINT(25.5903, 45.6452), 'Europe/Bucharest'),
    ('Bistro de l''Arte',       'RO', 'DEMOSEED', 'Brașov', 'Piața George Enescu 11 bis, Brașov',                  POINT(25.5868, 45.6427), 'Europe/Bucharest'),
    ('Casa Hirscher',           'RO', 'DEMOSEED', 'Brașov', 'Piața Sfatului 12-14, Brașov',                        POINT(25.5882, 45.6420), 'Europe/Bucharest'),
    ('Dei Frati',               'RO', 'DEMOSEED', 'Brașov', 'Piața George Enescu 16, Brașov',                      POINT(25.5866, 45.6430), 'Europe/Bucharest'),
    ('Pilvax',                  'RO', 'DEMOSEED', 'Brașov', 'Strada Michael Weiss 16, Brașov',                     POINT(25.5915, 45.6440), 'Europe/Bucharest'),

    -- Sibiu
    ('Kulinarium',              'RO', 'DEMOSEED', 'Sibiu', 'Piața Mică 12, Sibiu',                                 POINT(24.1527, 45.7983), 'Europe/Bucharest'),
    ('Crama Sibiul Vechi',      'RO', 'DEMOSEED', 'Sibiu', 'Strada Alexandru Papiu-Ilarian 3, Sibiu',              POINT(24.1495, 45.7962), 'Europe/Bucharest'),
    ('Café Wien',               'RO', 'DEMOSEED', 'Sibiu', 'Piața Huet 4, Sibiu',                                  POINT(24.1510, 45.7968), 'Europe/Bucharest'),
    ('Restaurant Hermania',     'RO', 'DEMOSEED', 'Sibiu', 'Strada Filarmonicii 2, Sibiu',                         POINT(24.1540, 45.7945), 'Europe/Bucharest'),

    -- Timișoara
    ('Casa Bunicii',            'RO', 'DEMOSEED', 'Timișoara', 'Strada Mareșal Alexandru Averescu 1B, Timișoara',  POINT(21.2330, 45.7470), 'Europe/Bucharest'),
    ('Locanda Del Corso',       'RO', 'DEMOSEED', 'Timișoara', 'Strada Mărășești 10, Timișoara',                   POINT(21.2265, 45.7570), 'Europe/Bucharest'),
    ('M Bistro',                'RO', 'DEMOSEED', 'Timișoara', 'Piața Unirii 14, Timișoara',                       POINT(21.2290, 45.7583), 'Europe/Bucharest'),
    ('Le Monelline',            'RO', 'DEMOSEED', 'Timișoara', 'Piața Unirii 6, Timișoara',                        POINT(21.2283, 45.7578), 'Europe/Bucharest'),

    -- Iași
    ('La Castel',               'RO', 'DEMOSEED', 'Iași', 'Aleea Mihail Sadoveanu 54, Iași',                        POINT(27.5600, 47.1925), 'Europe/Bucharest'),
    ('Mamma Mia',               'RO', 'DEMOSEED', 'Iași', 'Bulevardul Ștefan cel Mare și Sfânt 10-12, Iași',        POINT(27.5855, 47.1620), 'Europe/Bucharest'),
    ('Bistro La Noi',           'RO', 'DEMOSEED', 'Iași', 'Bulevardul Ștefan cel Mare și Sfânt 8, Iași',            POINT(27.5860, 47.1615), 'Europe/Bucharest');

INSERT INTO businesses (business_name, country_code, registration_id, city, address, geo, time_zone)
SELECT d.business_name, d.country_code, d.registration_id, d.city, d.address, d.geo, d.time_zone
  FROM demo_places d
 WHERE NOT EXISTS (SELECT 1 FROM businesses b
                    WHERE b.registration_id = 'DEMOSEED' AND b.business_name = d.business_name);

DROP TEMPORARY TABLE demo_places;

-- Make every demo place an active partner (shown in the app) until end of 2027.
INSERT INTO partners (business_id, last_relevant_date)
SELECT business_id, '2027-12-31' FROM businesses WHERE registration_id = 'DEMOSEED'
ON DUPLICATE KEY UPDATE last_relevant_date = VALUES(last_relevant_date);

-- Show what was added.
SELECT b.business_id, b.business_name, b.city, p.last_relevant_date AS partner_until
  FROM businesses b JOIN partners p ON p.business_id = b.business_id
 WHERE b.registration_id = 'DEMOSEED'
 ORDER BY b.city, b.business_name;
