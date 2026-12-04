# ขึ้น production บน k8s (รันคู่กับระบบเดิม)

v2 รุ่นใหม่บน DB ใหม่ กล่องยังส่งผ่านระบบเดิมจนกว่าจะปิดระบบเดิม log และ notification เริ่มเก็บใหม่
v2 ที่รันอยู่ก่อนหน้าเป็น POC ไม่ต้องย้ายข้อมูล รายละเอียดของ sync อยู่ใน [legacy-sync-contract](./legacy-sync-contract.md)

manifest อยู่ใน repo gitops โฟลเดอร์ `smtrack-v2/` (namespace `smtrack`, Argo CD)
TimescaleDB, Redis, RabbitMQ, MQTT และ S3 ไม่ได้ติดตั้งจากโฟลเดอร์นั้น

ทำตามลำดับ แต่ละขั้นมีจุดตรวจ **ไม่ผ่านอย่าทำขั้นถัดไป** ขั้นที่ 1-5 ไม่กระทบระบบที่ใช้งานอยู่

```
1 เตรียม infra → 2 แก้ gitops → 3 ตั้งค่า CI → 4 build image → 5 Secrets
→ 6 ปิด POC + เปิด v2 → 7 เปิด sync (แตะ production) → 8 ตรวจ → 9 งานตาม
```

## 1. เตรียม infrastructure และข้อมูล

| รายการ | ต้องได้ |
|---|---|
| TimescaleDB | database ว่างตัวใหม่ และ user ที่รัน migration ได้ รวม `CREATE EXTENSION timescaledb` (หรือสร้าง extension ไว้ก่อน) pod ใน cluster ต้องต่อถึง |
| Redis | DB index ที่ไม่มีใครใช้ (ใช้ Redis ใน cluster ได้) |
| RabbitMQ | broker/vhost **เดียวกับที่ `RABBITMQ_V2` ใน ConfigMap `rabbitmq-config` ชี้** และต้องเป็นคนละตัวกับ `RABBITMQ` |
| user ของ relay บน broker | สิทธิ์ publish เข้า exchange `legacy.sync` |
| S3/MinIO | bucket สำหรับ archive, รูปอุปกรณ์ และ firmware พร้อม access key (แอปไม่สร้าง bucket ให้) |
| MQTT | ยืนยัน broker และ user |
| DNS/TLS | host ใน `ingress.yaml` ชี้ ingress ของ cluster และ path `/log` ไม่ชนกับ ingress อื่นบน host เดียวกัน |

ข้อมูลของระบบเดิม:

- แก้ **probe ที่ซ้ำ channel ในกล่องเดียวกัน** ให้เหลือตัวที่ถูก ถ้าแก้หลังเปิด sync แล้วลบตัวที่ v2 ถืออยู่
  probe ช่องนั้นใน v2 จะหายไป
  ```sql
  SELECT sn, channel, count(*) FROM "Probes" GROUP BY 1, 2 HAVING count(*) > 1;
  ```
- หาทางต่อ DB ของ `smtrack-device-service` **ตรงที่ PostgreSQL** สำหรับ relay และ `psql`
  ⚠️ relay ใช้ session advisory lock ถ้าต่อผ่าน PgBouncer แบบ transaction pooling lock จะใช้ไม่ได้

## 2. แก้ gitops `smtrack-v2/`

### `configmap.yaml`

| key | ค่า | เหตุผล |
|---|---|---|
| `NOTIFICATION_PUSH_ENABLED` | `"false"` **(ยังไม่มีในไฟล์ ต้องเพิ่ม)** | ค่า default คือเปิด ถ้าไม่ใส่ v2 จะ push ซ้ำกับระบบเดิม |
| `ARCHIVE_S3_BUCKET` | **bucket ใหม่ที่ว่าง** | ไฟล์ในนี้ชื่อ `smtrack-log-archive` ซึ่งมี archive เก่าอยู่แล้ว DB ใหม่ไม่รู้จักไฟล์เหล่านั้น การสั่ง export เดือนเก่าจะเขียนทับได้ |
| `LEGACY_SYNC_ENABLED` | `"true"` | ใช้ queue ที่ job ตั้งคิว (ขั้น 6) สร้างไว้ |
| `TODO` ที่เหลือ | MQTT broker, S3 endpoint และ bucket, `CORS_ORIGIN` | `src/main.ts` ยังอนุญาตทุก origin ไม่ว่าจะตั้งค่าอะไร |

### เพิ่ม `legacy-sync-setup-job.yaml` (รันด้วยมือ ไม่ใส่ใน kustomization)

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: smtrack-v2-backend-legacy-sync-setup
  namespace: smtrack
  labels:
    app.kubernetes.io/name: smtrack-v2-backend
    app.kubernetes.io/component: legacy-sync-setup
spec:
  backoffLimit: 0
  activeDeadlineSeconds: 300
  template:
    metadata:
      labels:
        app.kubernetes.io/name: smtrack-v2-backend
        app.kubernetes.io/component: legacy-sync-setup
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 100
        runAsGroup: 101
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: setup
          image: docker.io/siamatic/smtrack-backend:test # ใส่ tag เดียวกับ kustomization.yaml
          imagePullPolicy: Always
          command: ["node", "dist/cli/legacy-sync-setup"]
          envFrom:
            - configMapRef:
                name: smtrack-v2-backend-config
            - secretRef:
                name: smtrack-v2-backend-secrets
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
```

### เพิ่ม `legacy-relay.yaml` (ยังไม่ใส่ใน kustomization จนถึงขั้น 7)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: smtrack-v2-legacy-relay
  namespace: smtrack
  labels:
    app.kubernetes.io/name: smtrack-v2-legacy-relay
  annotations:
    argocd.argoproj.io/sync-wave: "2"
spec:
  # ต้องมีตัวเดียวเสมอ: Recreate กันตัวใหม่ขึ้นก่อนตัวเก่าปล่อย lock
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app.kubernetes.io/name: smtrack-v2-legacy-relay
  template:
    metadata:
      labels:
        app.kubernetes.io/name: smtrack-v2-legacy-relay
    spec:
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 30
      securityContext:
        runAsNonRoot: true
        runAsUser: 100
        runAsGroup: 101
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: relay
          image: smtrack-backend # kustomize ใส่ tag ให้
          imagePullPolicy: Always
          command: ["node", "dist/cli/legacy-relay"]
          envFrom:
            - secretRef:
                name: smtrack-v2-legacy-relay
          resources:
            requests:
              cpu: 25m
              memory: 128Mi
            limits:
              memory: 384Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
```

### ที่เหลือ

- **ลบ `legacy-backfill-job.yaml`** ห้ามใช้ร่วมกับ relay (ใช้นาฬิกาตัดสินคนละชุด)
- แก้หัวข้อ "Legacy sync" ใน `README.md` ให้ชี้มาที่เอกสารนี้ และเพิ่ม Secret `smtrack-v2-legacy-relay`
  ใน `secrets.example.yaml`
- ตรวจ: `kubectl kustomize .` ผ่าน และ `git status` **ไม่เห็นไฟล์ใน `secrets/`**
- commit และ push โฟลเดอร์ `smtrack-v2/` (ยังไม่ถูก commit) ยังไม่มีอะไร deploy เพราะยังไม่ได้ apply Argo Application

## 3. ตั้งค่า GitHub Actions ของ repo backend

Settings → Secrets and variables → Actions

| ชนิด | ชื่อ | ค่า |
|---|---|---|
| variable | `GITOPS_REPOSITORY` | `<owner>/<repo gitops>` |
| secret | `GITOPS_TOKEN` | fine-grained PAT เฉพาะ repo gitops สิทธิ์ Contents: read and write |
| secret | `DOCKER_USERNAME`, `DOCKER_PASSWORD` | push `siamatic/smtrack-backend` และ `-migrate` ได้ |
| secret | `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | ไม่บังคับ |

workload เดิมใน cluster ไม่ได้ใช้ `imagePullSecrets` ถ้า repo image ใหม่เป็น private และ node ไม่มีสิทธิ์ดึง
ต้องเพิ่มใน manifest ทุกตัว

## 4. commit โค้ดและ build image

⚠️ repo backend เป็น **public** ตรวจว่าไม่มี secret, IP หรือข้อมูลลูกค้าก่อน commit

1. สร้าง branch, commit โค้ดรวม `.github/` แล้วเปิด PR (PR รันแค่ test ไม่ build image)
2. test ผ่านแล้วจึง merge เข้า `main` → CI build และ push image แล้ว bump tag ใน `smtrack-v2/kustomization.yaml`

**ตรวจ:** workflow เขียวครบ, มี image ทั้งสองตัวบน registry, tag ใน gitops เปลี่ยนเป็น `sha-xxxxxxx`

## 5. สร้าง Secrets

ไฟล์ใน `smtrack-v2/secrets/` ตอนนี้ยังเป็นค่าตัวอย่างทั้งหมด

| Secret | key | หมายเหตุ |
|---|---|---|
| `smtrack-v2-backend-secrets` | `DATABASE_URL` | DB ใหม่ |
| | `REDIS_URL` | DB index จากขั้น 1 |
| | `RABBITMQ_URL` | broker เดียวกับ `RABBITMQ_V2` |
| | `DEVICE_SECRET` | **ค่าเดียวกับ `smtrack-device-service`** กล่องจึงใช้ token เดิมได้ |
| | `JWT_SECRET` | ค่าที่ authentication-v2 ใช้ออก token |
| | `MQTT_*`, `*_S3_*_KEY` | |
| `smtrack-v2-backend-legacy-db` | `SOURCE_DATABASE_URL` | DB ของ device-service, user `SELECT` เฉพาะ `Devices`, `Probes`, `Configs`, `Repairs`, `Warranties` |
| | `SOURCE_LOG_DATABASE_URL` | DB ของ log-service, user `SELECT` บน `LogDays` (**บังคับ** สำหรับ reconcile) |
| `smtrack-v2-legacy-relay` (ใหม่) | `LEGACY_RELAY_DATABASE_URL` | ต่อตรง PostgreSQL ด้วย user `legacy_relay` (ขั้น 7) |
| | `LEGACY_RELAY_RABBITMQ_URL` | broker เดียวกับ `RABBITMQ_URL` |

```bash
kubectl apply -f secrets/<แต่ละไฟล์>.yaml
```

## 6. ปิด POC แล้วเปิด v2

1. **ปิด POC** ทุก instance รวมงาน archive POC ไม่ได้รันใน cluster นี้ ดู IP ของ consumer ได้จาก
   RabbitMQ management → Queues → `log_queue` → Consumers
   **ตรวจ:** `log_queue` และ `device_online_queue` มี consumer เป็น 0 ถ้าไม่ปิด ข้อความจะถูกแบ่งกัน
2. สร้างคิว (แก้ tag ใน job ก่อน):
   ```bash
   kubectl apply -f configmap.yaml
   kubectl apply -f legacy-sync-setup-job.yaml
   kubectl -n smtrack logs -f job/smtrack-v2-backend-legacy-sync-setup
   ```
3. job พิมพ์คำสั่ง `rabbitmqctl set_policy` ให้ รันบน broker (หรือสร้าง policy เดียวกันใน management UI)
   **ต้องทำก่อนเปิดแอป** ไม่อย่างนั้น message ที่ประมวลผลไม่ได้จะหาย ถ้า queue มี policy อยู่แล้วต้องรวมเป็นอันเดียว
4. เปิดแอป:
   ```bash
   kubectl apply -n argocd -f argocd/application.yaml
   kubectl -n smtrack logs job/smtrack-v2-backend-migrate
   kubectl -n smtrack rollout status deploy/smtrack-v2-backend
   ```
5. **ตรวจ:** `curl -fsS https://<host>/log/health`, certificate พร้อม, `log_queue` มี consumer ชุดเดียว,
   log ของแอปไม่มี error ต่อเนื่อง

ช่วงนี้ v2 ยังไม่รู้จักกล่อง log ที่เข้ามาจะไปอยู่ใน `log_queue_dlq` และ replay ในขั้น 8 จึงควรทำขั้น 7 ต่อทันที

## 7. เปิด sync ⚠️ ขั้นนี้แตะ DB production ของระบบเดิม

trigger อยู่ใน transaction ของระบบเดิม **ถ้า trigger พัง การเขียนของระบบเดิมจะพังด้วย**
ทำในช่วงที่มีคนแก้ข้อมูลน้อย และเปิด `99-uninstall.sql` เตรียมไว้

1. สำรอง DB ของ `smtrack-device-service`
2. จาก checkout ของ repo backend:
   ```bash
   psql "$LEGACY_DEVICE_ADMIN_URL" -v ON_ERROR_STOP=1 -f legacy-relay/sql/01-install.sql
   ```
   แล้วสร้าง user `legacy_relay` ตามท้ายไฟล์
3. **ตรวจทันที:** แก้ข้อมูลหนึ่งรายการผ่านระบบเดิม (เช่น remark ของอุปกรณ์ทดสอบ) ต้องบันทึกได้
   และมีแถวใน `legacy_outbox` ถ้าบันทึกไม่ได้ ให้รัน `99-uninstall.sql`
4. ใส่ snapshot (งดใช้ฟังก์ชันเปลี่ยนกล่องจนกว่าจะจบขั้น 8):
   ```bash
   psql "$LEGACY_DEVICE_ADMIN_URL" -v ON_ERROR_STOP=1 -f legacy-relay/sql/02-snapshot.sql
   ```
5. เพิ่ม `legacy-relay.yaml` ใน `resources` ของ `kustomization.yaml` แล้ว commit, push
   (ห้าม `kubectl scale` เอง Argo จะย้อนค่ากลับ)
   ```bash
   kubectl -n smtrack logs -f deploy/smtrack-v2-legacy-relay
   ```

**ตรวจ:** relay ขึ้น `legacy-relay started` และไม่ restart วน, `legacy_outbox` และ `legacy_sync_queue`
ลดเหลือ 0, `legacy_sync_dlq` เป็น 0

ถ้าคิวค้างและ log ของแอปมี `queue หยุดรอที่ข้อความนี้` ให้แก้ต้นเหตุตาม contract §6
**ห้ามข้ามข้อความ `legacy.device.swapped`**

## 8. ตรวจความครบถ้วน

1. replay log ที่เข้ามาก่อนโหลด metadata เสร็จ:
   ```bash
   kubectl -n smtrack exec deploy/smtrack-v2-backend -- node dist/cli/legacy-dlq replay log_queue
   kubectl -n smtrack exec deploy/smtrack-v2-backend -- node dist/cli/legacy-dlq
   ```
   แจ้งเตือนของระบบเดิมไม่มีเวลาติดมา `replay` จะเติม `createAt` จากเวลาที่ข้อความเข้า DLQ ให้
   ต้องใช้ image ที่มีความสามารถนี้ (คำสั่งจะรายงานจำนวนที่เติม และหยุดทันทีถ้าเจอแจ้งเตือนที่หาเวลาไม่ได้)
   **ห้าม replay `device_online_queue_dlq`** สถานะเก่าจะทับสถานะล่าสุด ตรวจสาเหตุแล้วค่อยล้าง
2. reconcile โดยยังไม่นับ log (วันแรก v2 ยังมี log ของเมื่อวานไม่ครบ) จาก checkout ของ repo backend
   หรือ Job ที่คัดลอกจาก CronJob แล้วเปลี่ยน args เป็น `["--skip-logs"]`:
   ```bash
   npm run build
   SOURCE_DATABASE_URL=... DATABASE_URL=... node dist/cli/legacy-reconcile --skip-logs
   ```
   ต้องไม่มี `error` ส่วน `online ไม่ตรง` เป็น `warn`
3. ตรวจด้วยตา: มี log ใหม่เข้าตลอด, เวลาของ log ตรงกับเวลาจริง, ผู้ใช้ login แล้วเห็นเฉพาะข้อมูล tenant
   ของตัวเอง, คิว `fcm_notification_queue` ว่าง
4. ลองแก้ชื่ออุปกรณ์ทดสอบในระบบเดิม แล้วดูว่าเปลี่ยนใน v2 ภายในไม่กี่วินาที

## 9. หลังขึ้นแล้ว

- **Alert:** `OTEL_EXPORTER_OTLP_ENDPOINT` ว่างอยู่ จึงไม่มี metrics ต้องตั้ง collector หรือเฝ้าจากภายนอกอย่างน้อย:
  `legacy_sync_queue` มีข้อความค้างเกิน 5 นาที, DLQ มากกว่า 0, relay restart, log `หยุดรอ`, Job ที่ Failed
- **Reconcile รายวัน:** หลังมี log ครบสองวันเต็ม
  ```bash
  kubectl -n smtrack patch cronjob smtrack-v2-backend-legacy-reconcile -p '{"spec":{"suspend":false}}'
  ```
- **`smtrack-insert-notification`:** build และ deploy รุ่นที่ส่ง `sourceId` และ `createAt` เพื่อกันแจ้งเตือนซ้ำ
- **Archive:** CronJob export เริ่มด้วย `--dry-run` ต้องทำ cut-over ตาม [archive-operations](./archive-operations.md)
  ก่อนข้อมูลครบ 6 เดือน ไม่อย่างนั้น retention จะลบข้อมูลที่ยังไม่ได้ archive
- **คง replica ของแอปไว้ที่ 1** (SSE ยังอยู่ในโปรเซส)

## ถอยกลับ

ระบบเดิมยังทำงานเต็มรูปแบบตลอดช่วงรันคู่ ผู้ใช้จึงไม่ต้องย้ายกลับ

| ปัญหา | ทำ |
|---|---|
| ระบบเดิมเขียนข้อมูลไม่ได้หรือช้าผิดปกติ | เอา relay ออกจาก kustomization แล้วรัน `99-uninstall.sql` ถ้าด่วนให้รัน SQL ก่อนได้เลย ระหว่างนั้น relay จะ restart วนจนกว่าจะเอาออก |
| relay มีปัญหา | เอาออกจาก kustomization การเปลี่ยนแปลงค้างใน outbox ไม่หาย (outbox โตขึ้นระหว่างหยุด) |
| v2 รุ่นใหม่มีปัญหา | revert commit ที่ bump tag ใน gitops ถ้ารุ่นนั้นมี migration แล้ว ให้ตรวจว่ารุ่นเก่าใช้ schema ใหม่ได้ |

ข้อความของระบบเดิมที่ส่งเข้าคิวระหว่าง v2 หยุดจะค้างรอในคิว ตั้ง `max-length` หรือเฝ้าดิสก์ของ broker ถ้าจะหยุดนาน

## ก่อนปิดระบบเดิม (ยังไม่ครอบคลุมในเอกสารนี้)

path `/log/notification` ของกล่อง, endpoint ตั้งค่าอุปกรณ์, ผู้ส่ง push จากคิว FCM, รายงานตามรอบ
และขั้นตอนวันตัดระบบ

## สิ่งที่ทดสอบแล้ว

- migration บน DB ว่าง, trigger และ snapshot และ relay บน PostgreSQL 18 กับสำเนาข้อมูลจริง, การเปลี่ยนกล่อง,
  การถอน trigger
- image ทั้งสอง target build ได้ และคำสั่งที่ manifest เรียกมีอยู่ใน image
- **ยังไม่ได้ทดสอบ:** การ deploy บน cluster, CI, broker จริง, ภาระของ trigger บนระบบที่ใช้งาน
