-- Empty-connection API key ciphertext (AES-256-GCM, enc:v1:).
ALTER TABLE bank_model_connection ADD COLUMN IF NOT EXISTS key_ciphertext TEXT NOT NULL DEFAULT '';
