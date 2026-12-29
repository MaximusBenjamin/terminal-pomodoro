# Supabase

The database, its tests and the edge functions.

## Someone who cannot sign in

tpom sends no mail, so a forgotten password is replaced by hand. A person who is
still signed in on one computer does not need this: Settings, `n`.

1. The request must name an email address that has an account. Find it in the
   dashboard under Authentication, Users, and copy its user UID.
2. Give that account a random temporary password with the admin API. The secret
   key is under Project Settings, API keys. Read it into the shell, so that it is
   not written down:

   ```bash
   read -rs SECRET_KEY              # paste the key, then enter
   PROJECT_URL=https://PROJECT.supabase.co
   USER_ID=the-user-uid
   TEMP=$(openssl rand -base64 18)

   curl -sS -o /dev/null -w '%{http_code}\n' -X PUT "$PROJECT_URL/auth/v1/admin/users/$USER_ID" \
     -H "apikey: $SECRET_KEY" -H "Authorization: Bearer $SECRET_KEY" \
     -H 'Content-Type: application/json' -d "{\"password\": \"$TEMP\"}"
   echo "$TEMP"
   ```

   It must print `200` before the password.
3. Send the temporary password **only to the account's own address**, never to
   another one. A sender's address can be faked; the mailbox cannot.
4. The person signs in with it and sets their own password: Settings, `n`. That
   also signs out their other devices.
