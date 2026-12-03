#!/usr/bin/env bash
# MySQL rename migration shared by upgrade.sh and its fixture test.
# Requires log_info/log_warn/log_error, INSTALL_DIR, ENV_FILE and docker.

# nexus_hilbert_migrate_mysql creates the renamed database/user and copies the
# legacy `ongrid` database when the new one is still empty. Only the mysql
# service is started here; the rest of the stack stays stopped until the
# migration succeeds. Safe to re-run: it skips a populated nexus_hilbert DB.
nexus_hilbert_migrate_mysql() {
    local mysql_password root_password new_tables old_tables i alert_sql
    mysql_password=$(grep -E '^MYSQL_PASSWORD=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    root_password=$(grep -E '^MYSQL_ROOT_PASSWORD=' "$ENV_FILE" 2>/dev/null | tail -n 1 | cut -d= -f2- || true)
    if [[ -z "$mysql_password" || -z "$root_password" ]]; then
        log_warn "MySQL credentials absent from .env; skipping database rename migration"
        return 0
    fi

    log_info "starting MySQL for database rename migration"
    (
        cd "$INSTALL_DIR"
        docker compose --env-file .env up -d mysql
    ) || return 1

    for (( i = 0; i < 60; i++ )); do
        if (
            cd "$INSTALL_DIR"
            docker compose --env-file .env exec -T mysql \
                sh -c 'exec mysqladmin ping -uroot -p"$MYSQL_ROOT_PASSWORD" --silent'
        ) >/dev/null 2>&1; then
            break
        fi
        sleep 1
    done
    if (( i == 60 )); then
        log_error "MySQL did not become ready for database rename migration"
        return 1
    fi

    count_tables() {
        local db=$1
        (
            cd "$INSTALL_DIR"
            docker compose --env-file .env exec -T mysql sh -c \
                "exec mysql -uroot -p\"\$MYSQL_ROOT_PASSWORD\" -N -B -e \"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='${db}'\""
        ) | tr -d '[:space:]'
    }
    has_table() {
        local db=$1 table=$2
        (
            cd "$INSTALL_DIR"
            docker compose --env-file .env exec -T mysql sh -c \
                "exec mysql -uroot -p\"\$MYSQL_ROOT_PASSWORD\" -N -B -e \"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='${db}' AND table_name='${table}'\""
        ) | tr -d '[:space:]'
    }

    # Identifiers are fixed constants; the password is operator input and is
    # escaped for a single-quoted SQL literal before it reaches the server.
    (
        cd "$INSTALL_DIR"
        {
            printf "CREATE DATABASE IF NOT EXISTS \`nexus_hilbert\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;\n"
            printf "CREATE USER IF NOT EXISTS 'nexus_hilbert'@'%%' IDENTIFIED BY '%s';\n" "${mysql_password//\'/\'\'}"
            printf "ALTER USER 'nexus_hilbert'@'%%' IDENTIFIED BY '%s';\n" "${mysql_password//\'/\'\'}"
            printf "GRANT ALL PRIVILEGES ON \`nexus_hilbert\`.* TO 'nexus_hilbert'@'%%';\n"
            printf "FLUSH PRIVILEGES;\n"
        } | docker compose --env-file .env exec -T mysql \
            sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" --default-character-set=utf8mb4'
    ) || return 1

    new_tables=$(count_tables nexus_hilbert)
    old_tables=$(count_tables ongrid)
    if [[ -n "$old_tables" && "$old_tables" != "0" && ( -z "$new_tables" || "$new_tables" == "0" ) ]]; then
        log_info "copying legacy MySQL database ongrid -> nexus_hilbert"
        (
            cd "$INSTALL_DIR"
            docker compose --env-file .env exec -T mysql sh -c \
                'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction --routines --triggers ongrid' \
                | docker compose --env-file .env exec -T mysql sh -c \
                    'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" --default-character-set=utf8mb4 nexus_hilbert'
        ) || return 1
    elif [[ -n "$new_tables" && "$new_tables" != "0" ]]; then
        log_info "MySQL database nexus_hilbert already has $new_tables tables; keeping it"
    else
        log_info "no legacy MySQL data found; GORM will create the schema"
    fi

    if [[ "$(has_table nexus_hilbert alert_rules)" == "1" ]]; then
        alert_sql="UPDATE alert_rules SET conditions_json = REPLACE(REPLACE(REPLACE(conditions_json, 'ongrid_instrumentation_source', 'nexus_hilbert_instrumentation_source'), 'ongrid_target_id', 'nexus_hilbert_target_id'), 'ongrid_source', 'nexus_hilbert_source') WHERE conditions_json LIKE '%ongrid_%';"
        (
            cd "$INSTALL_DIR"
            printf '%s\n' "$alert_sql" | docker compose --env-file .env exec -T mysql \
                sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" --default-character-set=utf8mb4 nexus_hilbert'
        ) || return 1
        log_info "rewrote stored alert selectors in nexus_hilbert"
    fi
}
