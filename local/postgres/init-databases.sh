#!/bin/bash
# Cria os bancos ngo_db e donation_db e aplica o schema de cada serviço.
# Executado automaticamente pelo container postgres na primeira inicialização.
set -euo pipefail

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres <<-EOSQL
	CREATE DATABASE ngo_db;
	CREATE DATABASE donation_db;
EOSQL

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname ngo_db -f /sql/ngo/init.sql
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname donation_db -f /sql/donation/init.sql
