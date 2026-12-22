-- One person, one account: emails are compared in lowercase from now on.
-- This fails if two accounts differ only in case, so check before deploying.
UPDATE users SET email = lower(email) WHERE email <> lower(email);
ALTER TABLE users ADD CONSTRAINT users_email_lowercase CHECK (email = lower(email));

-- Google's permanent ID for the person. NULL until they use Google.
ALTER TABLE users ADD COLUMN google_sub VARCHAR(255) UNIQUE;