-- =============================================================================
-- 002_backend.sql
--
-- Additions the backend needs on top of 001_schema.sql (your original schema,
-- unchanged). Run once, after 001:
--
--     mariadb -u root -p app_demo < migrations/002_backend.sql
--
-- Requires MariaDB 10.5+ (ST_Distance_Sphere, several triggers per event,
-- expression defaults). Every change is additive: no existing column, view or
-- trigger is altered or dropped.
-- =============================================================================
USE app_demo;

-- -----------------------------------------------------------------------------
-- users: soft deletion.
-- Deleting an account anonymises the row (username, email and password are
-- overwritten) instead of removing it. Reviews stay up, shown as "Deleted
-- user", so location scores do not jump. A hard DELETE would also cascade
-- through receipts -> reviews without firing triggers (see the rating cache
-- below).
-- -----------------------------------------------------------------------------
ALTER TABLE users
    ADD COLUMN deleted_at DATETIME NULL;

-- -----------------------------------------------------------------------------
-- businesses: coordinates and time zone.
--  * geo       - the location as POINT(longitude latitude), from the maps service.
--                The SPATIAL index makes "partners within R metres" a fast
--                index lookup instead of a full table scan.
--  * time_zone - IANA zone (e.g. Europe/Bucharest) from the maps service's time zone
--                API. "Same-day receipt" is judged in the location's local
--                time, not the server's.
--
-- A SPATIAL index needs a NOT NULL column, so the column is added as NULL,
-- existing rows are filled, then it is made NOT NULL. If businesses already
-- has rows, fill geo for them before the MODIFY or it will fail (by design,
-- so no location silently ends up at 0,0).
-- -----------------------------------------------------------------------------
ALTER TABLE businesses
    ADD COLUMN geo       POINT       NULL,
    ADD COLUMN time_zone VARCHAR(64) NOT NULL DEFAULT 'UTC';

-- Example for existing rows (replace with real coordinates):
-- UPDATE businesses SET geo = POINT(26.1025, 44.4268) WHERE business_id = 1;

ALTER TABLE businesses
    MODIFY COLUMN geo POINT NOT NULL,
    ADD SPATIAL INDEX idx_businesses_geo (geo);

-- -----------------------------------------------------------------------------
-- receipts: keep the OCR confidence next to the raw text already stored.
-- -----------------------------------------------------------------------------
ALTER TABLE receipts
    ADD COLUMN ocr_confidence DECIMAL(5,2) NULL;

-- -----------------------------------------------------------------------------
-- reviews: edit timestamp and the two indexes the API's queries need.
--  * idx_reviews_business - list one location's reviews, newest first, with
--                           keyset pagination (WHERE business_id=? AND rec_id<?).
--  * idx_reviews_user     - count a user's reviews (coupons) and list them.
-- The existing composite foreign-key index starts with receipt_id, so it
-- cannot serve either query.
-- -----------------------------------------------------------------------------
ALTER TABLE reviews
    ADD COLUMN edited_at DATETIME NULL,
    ADD INDEX idx_reviews_business (business_id, rec_id),
    ADD INDEX idx_reviews_user (user_id, rec_id);

-- -----------------------------------------------------------------------------
-- ocr_attempts: every receipt photo the OCR looked at, accepted or rejected.
-- receipts can only hold readable, verified receipts (receipt_number and
-- receipt_date are NOT NULL and the paper receipt must be unique), so failed
-- and low-confidence reads, and business ownership proofs, are kept here.
-- Use it to tune the confidence threshold and to investigate fraud.
-- -----------------------------------------------------------------------------
CREATE TABLE ocr_attempts (
    attempt_id    BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    purpose       ENUM('review','claim') NOT NULL,   -- review = user review, claim = business proof
    user_id       INT UNSIGNED NULL,                 -- set for purpose = review
    account_id    INT UNSIGNED NULL,                 -- set for purpose = claim
    business_id   INT UNSIGNED NULL,                 -- the location the receipt was for
    receipt_id    INT UNSIGNED NULL,                 -- set when a review receipt was accepted
    image_sha256  CHAR(64)     NOT NULL,
    engine        VARCHAR(32)  NOT NULL,             -- e.g. tesseract-5.3.4
    confidence    DECIMAL(5,2) NULL,                 -- 0-100, mean word confidence
    outcome       ENUM('accepted','rejected') NOT NULL,
    reject_reason VARCHAR(64)  NULL,                 -- machine-readable code, e.g. date_mismatch
    parsed_fields JSON         NULL,                 -- what the parser extracted
    raw_text      MEDIUMTEXT   NULL,                 -- full OCR text
    created_at    DATETIME(3)  NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX idx_ocr_user     (user_id, created_at),
    INDEX idx_ocr_account  (account_id, created_at),
    INDEX idx_ocr_business (business_id, created_at),
    INDEX idx_ocr_created  (created_at),
    CONSTRAINT fk_ocr_user     FOREIGN KEY (user_id)     REFERENCES users (user_id)                ON DELETE SET NULL,
    CONSTRAINT fk_ocr_account  FOREIGN KEY (account_id)  REFERENCES business_accounts (account_id) ON DELETE SET NULL,
    CONSTRAINT fk_ocr_business FOREIGN KEY (business_id) REFERENCES businesses (business_id)       ON DELETE SET NULL,
    CONSTRAINT fk_ocr_receipt  FOREIGN KEY (receipt_id)  REFERENCES receipts (receipt_id)          ON DELETE SET NULL
);

-- -----------------------------------------------------------------------------
-- refresh_tokens: long-lived login sessions.
-- Only a SHA-256 of each token is stored, so a database leak does not leak
-- usable tokens. Tokens rotate on every use; family_id groups one login's
-- chain so that reuse of an old token (a sign of theft) revokes the chain.
-- No foreign key because the row can belong to either account table.
-- -----------------------------------------------------------------------------
CREATE TABLE refresh_tokens (
    token_hash   BINARY(32)               NOT NULL PRIMARY KEY,
    family_id    BINARY(16)               NOT NULL,
    account_type ENUM('user','business')  NOT NULL,
    account_id   INT UNSIGNED             NOT NULL,
    expires_at   DATETIME                 NOT NULL,
    revoked_at   DATETIME                 NULL,
    created_at   DATETIME                 NOT NULL DEFAULT CURRENT_TIMESTAMP,
    INDEX idx_refresh_account (account_type, account_id),
    INDEX idx_refresh_family  (family_id),
    INDEX idx_refresh_expiry  (expires_at)
);

-- -----------------------------------------------------------------------------
-- coupons: discounts earned by writing reviews.
-- The rules live in the config file (coupons.rules). Each issued coupon
-- copies the discount, expiry and allowed locations at issue time, so editing
-- the rules later never changes coupons people already hold.
-- (user_id, rule_id, milestone) is unique, so deleting and re-posting a review
-- cannot earn the same coupon twice.
-- -----------------------------------------------------------------------------
CREATE TABLE coupons (
    coupon_id            BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    code                 CHAR(12)          NOT NULL UNIQUE,
    user_id              INT UNSIGNED      NOT NULL,
    rule_id              VARCHAR(64)       NOT NULL,
    milestone            INT UNSIGNED      NOT NULL,   -- review count that earned it
    discount_percent     TINYINT UNSIGNED  NOT NULL,
    description          VARCHAR(255)      NOT NULL,
    allowed_business_ids JSON              NULL,       -- NULL = any active partner
    issued_at            DATETIME          NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at           DATETIME          NOT NULL,
    redeemed_at          DATETIME          NULL,
    redeemed_business_id INT UNSIGNED      NULL,
    CONSTRAINT uq_coupon_milestone UNIQUE (user_id, rule_id, milestone),
    CONSTRAINT chk_coupon_discount CHECK (discount_percent BETWEEN 1 AND 100),
    INDEX idx_coupons_user (user_id, issued_at),
    CONSTRAINT fk_coupons_user     FOREIGN KEY (user_id)              REFERENCES users (user_id)          ON DELETE CASCADE,
    CONSTRAINT fk_coupons_business FOREIGN KEY (redeemed_business_id) REFERENCES businesses (business_id) ON DELETE SET NULL
);

-- -----------------------------------------------------------------------------
-- business_rating_cache: running review count and star sum per business.
--
-- The business_ratings view recomputes AVG() over every review on each read.
-- That is correct but too slow for "top 10 near me" at millions of users.
-- This table holds the same numbers, kept current by the triggers below in
-- the same transaction as the change, so a search reads one row per business.
-- Only reviews whose receipt is 'verified' count, matching visible_reviews.
--
-- Note: MariaDB does not fire triggers for rows removed by ON DELETE CASCADE.
-- The backend never hard-deletes users, and the nightly reconcile job
-- (jobs.rating_reconcile) rebuilds this table from the views as a safety net.
-- -----------------------------------------------------------------------------
CREATE TABLE business_rating_cache (
    business_id  INT UNSIGNED NOT NULL PRIMARY KEY,
    review_count INT          NOT NULL DEFAULT 0,  -- signed so a drift can never error out
    stars_sum    INT          NOT NULL DEFAULT 0,
    CONSTRAINT fk_rating_cache_business FOREIGN KEY (business_id)
        REFERENCES businesses (business_id) ON DELETE CASCADE
);

-- Fill it from the existing data.
INSERT INTO business_rating_cache (business_id, review_count, stars_sum)
SELECT v.business_id, COUNT(*), SUM(v.stars)
FROM visible_reviews v
GROUP BY v.business_id;

DELIMITER //

-- A new review always has a verified receipt (reviews_need_verified_insert
-- guarantees it), so it always counts.
CREATE TRIGGER rating_cache_review_insert AFTER INSERT ON reviews
FOR EACH ROW
BEGIN
    INSERT INTO business_rating_cache (business_id, review_count, stars_sum)
    VALUES (NEW.business_id, 1, NEW.stars)
    ON DUPLICATE KEY UPDATE review_count = review_count + 1,
                            stars_sum    = stars_sum + NEW.stars;
END//

-- Star change on an edited review: take the old stars out, put the new in.
CREATE TRIGGER rating_cache_review_update AFTER UPDATE ON reviews
FOR EACH ROW
BEGIN
    IF OLD.stars <> NEW.stars OR OLD.business_id <> NEW.business_id THEN
        UPDATE business_rating_cache
           SET review_count = review_count - 1, stars_sum = stars_sum - OLD.stars
         WHERE business_id = OLD.business_id;
        INSERT INTO business_rating_cache (business_id, review_count, stars_sum)
        VALUES (NEW.business_id, 1, NEW.stars)
        ON DUPLICATE KEY UPDATE review_count = review_count + 1,
                                stars_sum    = stars_sum + NEW.stars;
    END IF;
END//

-- Deleted review: only subtract if it was counted (receipt still verified).
CREATE TRIGGER rating_cache_review_delete AFTER DELETE ON reviews
FOR EACH ROW
BEGIN
    IF EXISTS (SELECT 1 FROM receipts
               WHERE receipt_id = OLD.receipt_id AND status = 'verified') THEN
        UPDATE business_rating_cache
           SET review_count = review_count - 1, stars_sum = stars_sum - OLD.stars
         WHERE business_id = OLD.business_id;
    END IF;
END//

-- A receipt moving into or out of 'verified' (e.g. a moderator rejects it)
-- adds or removes its review from the totals, exactly like visible_reviews.
CREATE TRIGGER rating_cache_receipt_status AFTER UPDATE ON receipts
FOR EACH ROW
BEGIN
    DECLARE v_stars TINYINT UNSIGNED;
    IF (OLD.status = 'verified') <> (NEW.status = 'verified') THEN
        -- SET ... = (subquery) yields NULL when there is no review, with no warning.
        SET v_stars = (SELECT stars FROM reviews WHERE receipt_id = NEW.receipt_id);
        IF v_stars IS NOT NULL THEN
            IF NEW.status = 'verified' THEN
                INSERT INTO business_rating_cache (business_id, review_count, stars_sum)
                VALUES (NEW.business_id, 1, v_stars)
                ON DUPLICATE KEY UPDATE review_count = review_count + 1,
                                        stars_sum    = stars_sum + v_stars;
            ELSE
                UPDATE business_rating_cache
                   SET review_count = review_count - 1, stars_sum = stars_sum - v_stars
                 WHERE business_id = NEW.business_id;
            END IF;
        END IF;
    END IF;
END//

-- Deleting a receipt cascades to its review without firing the review's
-- triggers, so subtract here, before the cascade happens.
CREATE TRIGGER rating_cache_receipt_delete BEFORE DELETE ON receipts
FOR EACH ROW
BEGIN
    DECLARE v_stars TINYINT UNSIGNED;
    IF OLD.status = 'verified' THEN
        SET v_stars = (SELECT stars FROM reviews WHERE receipt_id = OLD.receipt_id);
        IF v_stars IS NOT NULL THEN
            UPDATE business_rating_cache
               SET review_count = review_count - 1, stars_sum = stars_sum - v_stars
             WHERE business_id = OLD.business_id;
        END IF;
    END IF;
END//

DELIMITER ;
