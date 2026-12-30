# Supabase

The database, its tests and the edge functions.

## Mail: the code for a new password

tpom sends one kind of mail: a code that lets somebody who forgot their
password choose a new one (`ctrl+f` at sign-in, or `tpom reset-password`). The
mail goes through Resend. Until the settings below are made, the server cannot
send it and tpom says so. `config.toml` does this for a local stack only; the
live server is set in the dashboards.

In Resend: add and verify the domain `tpom.maxbakker.com` (put the DNS records
it shows at the domain), leave open and click tracking off, and make an API key
that may only send, limited to that domain. The key goes into the Supabase
dashboard and nowhere else: not into this repository.

In the Supabase dashboard, under Authentication:

| Page | Setting | Value |
|---|---|---|
| Emails, SMTP Settings | Enable custom SMTP | on |
| | Sender email address | `noreply@tpom.maxbakker.com` |
| | Sender name | `tpom` |
| | Host | `smtp.resend.com` |
| | Port number | `465` |
| | Username | `resend` |
| | Password | the Resend API key |
| | Minimum interval per user | 60 seconds (tpom waits this long before it sends again) |
| Rate Limits | Emails per hour | `30` |
| Emails, Templates, Reset password | Subject | `Your tpom password code` |
| | Body | all of [`templates/recovery.html`](templates/recovery.html) |
| Sign In / Providers, Email | Email OTP expiration | `900` seconds (the mail and tpom say 15 minutes) |
| | Email OTP length | `6` (tpom takes 6 to 10 digits) |

Leave "Secure password change" and "Require current password" off. Then ask for
a code for an account of your own and use it.

## Someone who gets no code

A person who is still signed in on one computer can set a new password there:
Settings, `n`. Otherwise it is replaced by hand.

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
