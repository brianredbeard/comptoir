-- Create application database
CREATE DATABASE chatplatform;

-- Create SpiceDB backing database
CREATE DATABASE chatplatform_spicedb;

-- Create application user
CREATE USER chatplatform WITH PASSWORD 'devpassword';

-- Grant privileges on application database
GRANT ALL PRIVILEGES ON DATABASE chatplatform TO chatplatform;

-- Connect to application database to set up extensions
\c chatplatform

-- Enable required extensions
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "pgvector";

-- Grant schema privileges to app user
GRANT ALL ON SCHEMA public TO chatplatform;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT ALL ON TABLES TO chatplatform;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT ALL ON SEQUENCES TO chatplatform;

-- Verify pgvector is available
SELECT extname, extversion FROM pg_extension WHERE extname = 'vector';
