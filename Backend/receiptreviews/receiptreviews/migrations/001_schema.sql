CREATE DATABASE IF NOT EXISTS app_demo CHARACTER SET utf8mb4;
USE app_demo;

CREATE TABLE users (
    user_id       INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    username      VARCHAR(50)  NOT NULL UNIQUE,
    email         VARCHAR(254) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    join_date     DATE         NOT NULL DEFAULT (CURRENT_DATE)
);

-- Every business that can appear on a receipt and be reviewed
-- Logins for businesses. One account can manage several locations
CREATE TABLE business_accounts (
    account_id    INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    email         VARCHAR(254) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    receipt_name  VARCHAR(200) NOT NULL,     -- legal name as printed on receipts
    created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE businesses (
    business_id     INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    account_id      INT UNSIGNED NULL,        -- NULL = not claimed yet
    business_name   VARCHAR(150) NOT NULL,    -- name from the maps API, shown in the app
    maps_place_id   VARCHAR(255) NULL UNIQUE, -- the maps API's ID for this place
    country_code    CHAR(2)      NOT NULL,    -- ISO 3166-1, e.g. RO, DE, US
    registration_id VARCHAR(50)  NULL,        -- CUI, VAT number, EIN, etc.
    city            VARCHAR(100) NULL,
    address         VARCHAR(255) NULL,
    -- not unique: several locations can share one company ID
    INDEX idx_business_registration (country_code, registration_id),
    CONSTRAINT fk_businesses_account FOREIGN KEY (account_id)
        REFERENCES business_accounts (account_id) ON DELETE SET NULL
);

-- Only businesses that bought a promotion from us
CREATE TABLE partners (
    business_id        INT UNSIGNED PRIMARY KEY,
    last_relevant_date DATE NOT NULL,         -- subscription expiry
    CONSTRAINT fk_partners_business FOREIGN KEY (business_id)
        REFERENCES businesses (business_id) ON DELETE CASCADE
);

-- A single row holding the rules for promoting a partner
CREATE TABLE promotion_rules (
    rule_id     TINYINT UNSIGNED PRIMARY KEY DEFAULT 1,
    min_stars   DECIMAL(3,2) NOT NULL,
    min_reviews INT UNSIGNED NOT NULL,
    CONSTRAINT chk_single_row CHECK (rule_id = 1),
    CONSTRAINT chk_min_stars CHECK (min_stars BETWEEN 1 AND 5)
);
INSERT INTO promotion_rules (min_stars, min_reviews) VALUES (3.50, 5);

CREATE TABLE receipts (
    receipt_id     INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    user_id        INT UNSIGNED NOT NULL,
    business_id    INT UNSIGNED NOT NULL,
    receipt_number VARCHAR(64)  NOT NULL,   -- text keeps leading zeros and letters
    receipt_date   DATE         NOT NULL,
    ocr_raw_text   TEXT         NULL,
    total_amount   DECIMAL(12,2) NULL,        -- read from the receipt by OCR
    currency       CHAR(3)      NULL,         -- ISO 4217: RON, EUR, USD
    image_sha256   CHAR(64)     NULL UNIQUE,
    status         ENUM('pending','verified','rejected') NOT NULL DEFAULT 'pending',
    uploaded_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT chk_total CHECK (total_amount >= 0),
    CONSTRAINT chk_currency CHECK ((total_amount IS NULL) = (currency IS NULL)),
    -- the same paper receipt can only be registered once
    CONSTRAINT uq_receipt UNIQUE (business_id, receipt_number, receipt_date),
    -- target for the foreign key in reviews
    CONSTRAINT uq_receipt_owner UNIQUE (receipt_id, user_id, business_id),
    CONSTRAINT fk_receipts_user FOREIGN KEY (user_id)
        REFERENCES users (user_id) ON DELETE CASCADE,
    CONSTRAINT fk_receipts_business FOREIGN KEY (business_id)
        REFERENCES businesses (business_id)
);

CREATE TABLE reviews (
    rec_id      INT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    receipt_id  INT UNSIGNED     NOT NULL UNIQUE,   -- one review per receipt
    user_id     INT UNSIGNED     NOT NULL,
    business_id INT UNSIGNED     NOT NULL,
    post_date   DATE             NOT NULL DEFAULT (CURRENT_DATE),
    stars       TINYINT UNSIGNED NOT NULL,
    review_text TEXT             NOT NULL,
    price_level TINYINT UNSIGNED NULL,   -- 1 = cheap ... 4 = very expensive
    CONSTRAINT chk_price_level CHECK (price_level BETWEEN 1 AND 4),
    CONSTRAINT chk_stars CHECK (stars BETWEEN 1 AND 5),
    CONSTRAINT chk_length CHECK (CHAR_LENGTH(TRIM(review_text)) >= 40),
    -- the receipt must belong to this user and this business
    CONSTRAINT fk_reviews_receipt FOREIGN KEY (receipt_id, user_id, business_id)
        REFERENCES receipts (receipt_id, user_id, business_id) ON DELETE CASCADE
);

DELIMITER //
CREATE TRIGGER reviews_need_verified_insert BEFORE INSERT ON reviews
FOR EACH ROW
BEGIN
    IF NOT EXISTS (SELECT 1 FROM receipts
                   WHERE receipt_id = NEW.receipt_id AND status = 'verified') THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Receipt is not verified';
    END IF;
END//
CREATE TRIGGER reviews_need_verified_update BEFORE UPDATE ON reviews
FOR EACH ROW
BEGIN
    IF NOT EXISTS (SELECT 1 FROM receipts
                   WHERE receipt_id = NEW.receipt_id AND status = 'verified') THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Receipt is not verified';
    END IF;
END//
DELIMITER ;

-- Show these in the app: hides reviews whose receipt was later rejected
CREATE VIEW visible_reviews AS
SELECT rv.*, rc.total_amount, rc.currency
FROM reviews rv
JOIN receipts rc ON rc.receipt_id = rv.receipt_id
WHERE rc.status = 'verified';

CREATE VIEW user_review_counts AS
SELECT u.user_id, u.username, COUNT(v.rec_id) AS review_count
FROM users u
LEFT JOIN visible_reviews v ON v.user_id = u.user_id
GROUP BY u.user_id, u.username;

CREATE VIEW business_ratings AS
SELECT b.business_id, b.business_name,
       COUNT(v.rec_id) AS review_count,
       AVG(v.stars)    AS average_stars
FROM businesses b
LEFT JOIN visible_reviews v ON v.business_id = b.business_id
GROUP BY b.business_id, b.business_name;

-- Paying partners that currently qualify to be shown near the top
CREATE VIEW promoted_partners AS
SELECT br.*, p.last_relevant_date
FROM partners p
JOIN business_ratings br ON br.business_id = p.business_id
CROSS JOIN promotion_rules pr
WHERE p.last_relevant_date >= CURRENT_DATE
  AND br.review_count >= pr.min_reviews
  AND br.average_stars >= pr.min_stars;

-- Price summary per business, kept separate for each currency
CREATE VIEW business_prices AS
SELECT business_id, currency,
       COUNT(*)                    AS priced_reviews,
       MIN(total_amount)           AS min_paid,
       ROUND(AVG(total_amount), 2) AS average_paid,
       MAX(total_amount)           AS max_paid
FROM visible_reviews
WHERE total_amount IS NOT NULL
GROUP BY business_id, currency;
