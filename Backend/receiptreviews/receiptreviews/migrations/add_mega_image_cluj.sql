-- add_mega_image_cluj.sql: DEMO DATA. Adds the Mega Image store at
-- Strada Constanța 10, Cluj-Napoca (from a real receipt) as an active
-- partner, listed in the app like any other spot. Safe to run more than once.
--
--     mariadb -u root -p -e "source migrations/add_mega_image_cluj.sql"
USE app_demo;

INSERT INTO businesses (business_name, country_code, registration_id, city, address, geo, time_zone)
SELECT 'Mega Image', 'RO', 'DEMOSEED', 'Cluj-Napoca', 'Strada Constanța 10, Cluj-Napoca',
       POINT(23.6080, 46.7745), 'Europe/Bucharest'
 WHERE NOT EXISTS (SELECT 1 FROM businesses
                    WHERE business_name = 'Mega Image' AND address = 'Strada Constanța 10, Cluj-Napoca');

INSERT INTO partners (business_id, last_relevant_date)
SELECT business_id, '2027-12-31' FROM businesses
 WHERE business_name = 'Mega Image' AND address = 'Strada Constanța 10, Cluj-Napoca'
ON DUPLICATE KEY UPDATE last_relevant_date = VALUES(last_relevant_date);

SELECT b.business_id, b.business_name, b.address, p.last_relevant_date AS partner_until
  FROM businesses b JOIN partners p ON p.business_id = b.business_id
 WHERE b.business_name = 'Mega Image';
