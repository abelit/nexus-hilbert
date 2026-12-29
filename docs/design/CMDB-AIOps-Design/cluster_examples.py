"""Synthetic examples for the offline CMDB design. No production identifiers."""

import uuid

NOW = "2026-12-20T10:00:00Z"
STAMP = "2026-12-20 10:00:00"
START = "2026-12-20T09:59:00Z"
END = "2026-12-20T10:01:00Z"
NS = uuid.UUID("8f3c2a1e-5b7d-4c9a-9e21-7d6b4f0a1c23")


class Case:
    def __init__(self, d, key, title, pattern, decision, refs, app="host"):
        self.d, self.prefix = d, key.lower()
        self.n, self.e = {}, []
        self.c = dict(
            id=key,
            title=title,
            pattern=pattern,
            decision=decision,
            references=refs.split(),
            synthetic=True,
            tenant="example",
            as_of=NOW,
            root="svc",
            nodes=self.n,
            edges=self.e,
            replicas=[],
            paths=[],
            faults=[],
            history=[],
        )
        for line in (
            "domain biz 电商域",
            "line product_line 交易产品线",
            "product product 商城",
            "biz business_service 下单业务",
            "app application 订单应用",
            "callerApp application 门户",
            "caller application_service 结算服务",
            "svc application_service 订单服务",
            "ops team 交易保障组",
        ):
            self.node(*line.split())
        self.connect("domain R001 line R002 product R003 biz R005 svc R011 dg R012 si")
        self.connect("callerApp R004 caller R016 svc")
        for a, k, b in [("cg", "R018", "dg"), ("ci", "R145", "si")]:
            self.edge(a, k, b, operation="submit", observation_ref=self.prefix + "-trace", window_seconds=60)
        self.connect("biz R005 caller R011 cg R012 ci R043 webHost")
        for a, k, b in [
            ("app", "R004", "svc"),
            ("ops", "R113", "biz"),
            ("ops", "R114", "svc"),
            ("ops", "R115", "dg"),
            ("biz", "R006", "svc"),
        ]:
            self.edge(a, k, b)
        self.group("cg", "caller", "host")
        self.instance("ci", "host")
        self.host("webHost", "web")
        self.group("dg", "svc", app)
        self.endpoint("front", "业务入口", "https", 443)
        self.edge("front", "R023", "dg", weight_percent=100, operation="submit")
        self.edge("front", "R024", "si", weight_percent=100, operation="submit")
        self.edge("caller", "R146", "front")
        if app == "kubernetes":
            uid = self.prefix + "-k8s"
            self.node("kc", "k8s_cluster", "业务集群", cluster_uid=uid)
            self.node("kn", "k8s_node", "工作节点", cluster_uid=uid, node_uid=uid + "-node", node_name="node-1")
            self.node(
                "work",
                "k8s_workload",
                "订单工作负载",
                workload_kind="deployment",
                desired_replicas=1,
                min_ready=1,
                namespace="orders",
                namespace_uid=uid + "-ns",
                cluster_uid=uid,
            )
            self.instance("si", app, pod_uid=uid + "-pod", cluster_uid=uid, namespace_uid=uid + "-ns")
            self.host("ecs", "cloud-a", "cloud_instance")
            self.connect("dg R033 work R034 si R037 kn R038 ecs")
            self.edge("work", "R035", "kc")
            self.edge("kn", "R036", "kc")
            self.watch("kc", "VIEW04")
        else:
            self.instance("si", app)
            self.edge("si", "R043", self.host("appHost", "api"))
        self.watch("svc", "R125")
        for target, rule in [("biz", "R126"), ("svc", "R127")]:
            a = target + "Slo"
            self.node(
                a,
                "slo",
                "成功率目标 " + target,
                subject_type=self.n[target]["model"],
                subject_ref="@" + target,
                threshold_unit="percent",
                window_seconds=2592000,
                slo_threshold=99.9,
                sli_query_ref=self.prefix + "-" + a,
            )
            self.edge(a, rule, target)

    def node(self, a, m, label, **kwargs):
        assert a not in self.n, a
        plan = self.d["plan"]
        if m in self.d["models"]:
            model = self.d["models"][m]
            base = model["fields"]
            future = plan["extensions"].get(m, {}).get("bindings", {})
        else:
            model = plan["models"][m]
            base = {}
            future = model["bindings"]
        fields = {**base, **future}
        sid = self.prefix + "-" + a.lower()
        uid = str(uuid.uuid5(NS, "example:" + m + ":" + sid))
        defaults = dict(
            name=label + " · " + self.c["id"],
            code=sid,
            alias=label,
            environment="test",
            uuid=uid,
            native_id=sid,
            external_id=sid,
            source_system="example",
            observed_at=STAMP,
            scope_ref=self.prefix + "-lab",
            owner_team=self.prefix + "-ops",
            lifecycle_status="in_use",
        )
        if "ha_role" in kwargs:
            defaults.update(role_epoch="term-7", role_observed_at=STAMP)
        vals = {k: v for k, v in defaults.items() if k in fields}
        key = model["key"]
        vals.setdefault(key, uid if fields[key] == "system" else sid)
        vals.update(kwargs)
        assert vals.keys() <= fields.keys(), (m, vals.keys() - fields.keys())
        values, proposed = {}, {}
        for k, v in vals.items():
            dest = proposed if k in future or v in plan["choices"].get(k, []) else values
            dest[k] = v
        self.n[a] = dict(model=m, label=label, source_id=sid, values=values, proposed=proposed)
        return a

    def edge(self, a, k, b, **props):
        p = self.d["rules"][k]["predicate"]
        source = {
            "CALLS": "trace",
            "ROUTES_TO": "router",
            "REPLICATES_TO": "replication_channel",
            "HAS_MEMBER": "membership",
            "RUNS_ON": "inventory",
            "MONITORS": "monitor",
        }.get(p, "configuration")
        if k == "R016":
            props.update(
                observation_ref=self.prefix + "-trace", operation="submit", requests=1200, errors=2, window_seconds=60
            )
        if k in ("R145", "R018"):
            source = "trace"
        evidence = dict(
            synthetic=True,
            source=source,
            id=self.prefix + "-e" + str(len(self.e) + 1),
            observed_at=NOW,
            valid_from=START,
            valid_to=END,
        )
        self.e.append(dict(src=a, rule=k, dst=b, props=props, evidence=evidence))

    def connect(self, line):
        parts = line.split()
        for i in range(0, len(parts) - 1, 2):
            self.edge(*parts[i : i + 3])

    def group(self, key, svc, kind, site="east", ha="active", slot="blue"):
        self.node(
            key,
            "deployment_group",
            "部署组 " + key,
            service_ref=self.n[svc]["values"]["application_service_code"],
            runtime_kind=kind,
            min_ready=1,
            ha_role=ha,
            rollout_slot=slot,
            site_ref=site,
        )

    def instance(self, key, kind, site="east", role="active", **more):
        self.node(
            key,
            "service_instance",
            "服务副本 " + key,
            runtime_kind=kind,
            site_ref=site,
            object_generation="1",
            ha_role=role,
            **more,
        )

    def endpoint(self, a, label, protocol, port, access="read-write"):
        self.node(
            a,
            "service_endpoint",
            label,
            endpoint_kind="vip",
            endpoint_protocol=protocol,
            listen_port=port,
            access_role=access,
            route_id=self.prefix + "-" + a,
        )

    def watch(self, target, rule):
        a = "watch-" + target
        self.node(
            a,
            "monitor_target",
            "监控 " + target,
            subject_type=self.n[target]["model"],
            subject_ref="@" + target,
            scrape_job=self.prefix + "-" + target,
        )
        self.edge(a, rule, target)

    def cloud(self):
        if "cloud" not in self.n:
            self.node("cloud", "platform", "公有云", platform_type="public_cloud")
            self.edge("ops", "R163", "cloud")

    def host(self, a, zone, kind="physical_server"):
        opts = {}
        if kind == "cloud_instance":
            self.cloud()
            opts = dict(instance_id=self.prefix + "-" + a, region="cloud-1", zone=zone)
            self.edge(a, "R047", "cloud")
        elif kind == "virtual_machine":
            if "virt" not in self.n:
                self.node("virt", "platform", "虚拟化平台", platform_type="virtualization")
                self.edge("ops", "R163", "virt")
            opts = dict(hypervisor_type="kvm", vm_uuid=str(uuid.uuid5(NS, self.prefix + "-" + a)))
            self.edge(a, "R045", self.host(a + "Bare", zone))
            self.edge(a, "R047", "virt")
        else:
            site = "west" if zone.startswith("west") else "east"
            if site not in self.n:
                self.node(site, "dcim_region", "地域 " + site)
                self.node(site + "Idc", "dcim_idc", "数据中心 " + site)
                self.node(site + "Room", "dcim_server_room", "机房 " + site)
                self.connect(f"{site} R049 {site}Idc R050 {site}Room")
            rack = "rack-" + zone
            if rack not in self.n:
                self.node(
                    rack,
                    "dcim_rack",
                    "机柜 " + zone,
                    rack_code=self.prefix + "-" + zone,
                    rack_order=len(self.n),
                    u_count=42,
                    free_u_count=20,
                )
                self.edge(site + "Room", "R051", rack)
            self.edge(rack, "R052", a)
            opts = dict(serial_number=self.prefix + "-" + a)
        return self.node(a, "host", "主机 " + a, host_kind=kind, failure_domain=zone, **opts)

    def cluster(self, engine, kind, ha, distribution, write, scope, count, mode="async", key="pool", **options):
        self.node(
            key,
            "db_cluster",
            "数据库集群 " + key,
            db_type=engine,
            cluster_type=kind,
            cluster_size=count,
            ha_mode=ha,
            data_distribution=distribution,
            write_policy=write,
            role_scope=scope,
            replication_mode=mode,
            site_ref="east" if key == "pool" else "west",
            **options,
        )
        self.edge("ops", "R116", key)
        self.watch(key, "R154")
        if key == "pool":
            self.edge("svc", "R058", key)
            self.edge("si", "R062", key)
            self.endpoint(
                "entry",
                "数据库入口",
                engine,
                dict(oracle=1521, postgresql=5432, mongodb=27017, tidb=4000).get(engine, 3306),
            )
            self.edge("svc", "R146", "entry")

    def db(self, a, role, access, zone, group="pool", carrier="physical_server", **extra):
        engine = self.n[group]["values"]["db_type"] if group else "mysql"
        if role:
            extra.update(ha_role="replica" if role == "secondary" else role)
            if role in self.d["attributes"]["cluster_role"]["choices"]:
                extra.update(cluster_role=role)
        self.node(
            a,
            "database",
            "数据库实例 " + a,
            db_name="orders",
            db_type=engine,
            database_role=access,
            site_ref="west" if zone.startswith("west") else "east",
            run_mode={"virtual_machine": "vm", "managed": "rds"}.get(carrier, "host"),
            failure_domain=zone,
            **extra,
        )
        if group:
            self.edge(group, "R063", a)
        if carrier == "managed":
            self.cloud()
            self.edge(a, "R068", "cloud")
        else:
            self.edge(a, "R065", self.host(a + "Host", zone, carrier))

    def component(self, a, kind, role, zone, pool="pool", association="HA01", host=None, **extra):
        self.node(
            a,
            "cluster_component",
            kind + " · " + a,
            component_type=kind,
            component_role=role,
            runtime_kind="host",
            node_id=a,
            failure_domain=zone,
            object_generation="1",
            **extra,
        )
        self.edge(pool, association, a)
        self.edge(a, "HA09", host or self.host(a + "Host", zone))

    def replication(self, a, b, mode="async", scope="orders", cache=False, cross=False):
        self.edge(
            a,
            "R193" if cache else "R064",
            b,
            replication_mode=mode,
            replication_channel=a + "-" + b,
            replication_scope=scope,
            shard_scope=scope,
            role_epoch="term-7",
            cross_site=cross,
            promotion_eligible=self.n[b]["proposed"].get("promotion_eligible"),
            health_source_ref="monitor-" + b,
            failover_policy_ref=self.prefix + "-policy",
        )

    def replica(self, scope, unit, member, role, voting=False, cluster="pool", **extra):
        self.c["replicas"].append(
            dict(
                tenant="example",
                cluster_ref=cluster,
                scope_type=scope,
                scope_id=unit,
                replica_id=unit + "-" + member,
                generation="1",
                member_ref=member,
                replica_role=role,
                voting=voting,
                role_epoch="term-7",
                source="engine",
                observed_at=NOW,
                valid_from=START,
                valid_to=END,
                **extra,
            )
        )

    def route(self, target, key="entry", weight=100, operation="write", rule="R028", **more):
        self.edge(key, rule, target, weight_percent=weight, operation=operation, role_epoch="term-7", **more)

    def cache(self, kind, count, shards, ha, **extra):
        self.node(
            "pool",
            "cache_mw_cluster",
            "缓存集群",
            comp_type="redis",
            cluster_type=kind,
            desired_replicas=count,
            shard_count=shards,
            replication_factor=count // shards,
            ha_mode=ha,
            role_scope="shard" if shards > 1 else "cluster",
            replication_mode="async",
            data_distribution="sharded" if shards > 1 else "replicated",
            write_policy="per_shard" if shards > 1 else "single_writer",
            **extra,
        )
        self.connect("svc R166 pool")
        self.connect("si R187 pool")
        self.connect("ops R201 pool")
        self.watch("pool", "VIEW01")
        self.endpoint("entry", "缓存发现入口", "redis", 6379)
        self.edge("svc", "R146", "entry")
        self.route("pool", operation="discover", rule="R176")

    def redis(self, a, role, shard, zone, slots=None, kind="host"):
        opts = {}
        if slots:
            opts["slot_ranges"] = slots
        if kind == "container":
            opts["container_native_id"] = self.prefix + "-" + a
            self.node(a + "Box", "container", "缓存容器 " + a, runtime_type="docker", **opts)
            self.edge(a, "R194", a + "Box")
            self.edge(a + "Box", "R042", self.host(a + "Vm", zone, "virtual_machine"))
        elif kind == "kubernetes":
            opts["pod_uid"] = self.prefix + "-" + a + "-pod"
            self.edge(a, "R195", "kn")
        else:
            self.edge(a, "R093", self.host(a + "Host", zone))
        self.node(
            a,
            "cache_mw_instance",
            "缓存节点 " + a,
            ha_role=role,
            shard_id=shard,
            shard_scope=shard,
            node_id=a,
            runtime_kind=kind,
            failure_domain=zone,
            listen_port=6379,
            **opts,
        )
        self.edge("pool", "R092", a)
        self.watch(a, "VIEW02")

    def dr(self, member, rule):
        self.node(
            "dr",
            "dr_protection_group",
            "容灾保护组",
            dr_strategy="active_standby",
            rpo_seconds=60,
            rto_seconds=900,
            recovery_point_at="2026-12-20 09:59:40",
            protected_service_ref=self.n["svc"]["values"]["application_service_code"],
        )
        self.edge("ops", "R184", "dr")
        self.edge("dr", rule, member, member_site="east", protection_role="primary", recovery_order=1)
        self.edge("dr", "R177", "dg", member_site="east", recovery_order=2)

    def fault(self, target, event, evidence, state, impact, action, guard):
        self.c["faults"].append(
            dict(
                target=target,
                event=event,
                evidence=evidence,
                state=state,
                impact=impact,
                action=action,
                counterexample=guard,
            )
        )

    def finish(self):
        self.d["cases"].append(self.c)


def cases(d):
    def new(*args):
        return Case(d, *args)

    x = new(
        "S01",
        "MySQL · 一主两从与读写分离",
        "有向复制",
        "主库接写，两条独立通道分别使用半同步和异步。当前读流量只在副本间分担。",
        "MYSQL",
    )
    x.cluster(
        "mysql",
        "mys-replication",
        "primary_replica",
        "replicated",
        "single_writer",
        "cluster",
        3,
        "mixed",
        read_policy="replica_preferred",
        failover_policy_ref="s01-policy",
    )
    x.db("m1", "primary", "rw", "east-a", carrier="virtual_machine")
    x.route("m1")
    x.endpoint("ro", "只读入口", "mysql", 3306, "read")
    x.edge("svc", "R146", "ro")
    for i, a in enumerate(("m2", "m3")):
        x.db(
            a,
            "replica",
            "ro",
            ["east-b", "east-c"][i],
            carrier="virtual_machine",
            promotion_eligible=i == 0,
            promotion_priority=i + 1,
        )
        x.replication("m1", a, ["semi_sync", "async"][i])
        x.route(a, "ro", [70, 30][i], "read")
    x.fault(
        "m1",
        "写主失联",
        "旧主已隔离，候选 m2 追平，入口尚未切换，写探测失败。",
        "failing_over",
        "订单提交受阻，可接受旧数据的读请求单独评估。",
        "核实隔离、事务位置、任期与写探测。",
        "已经选主不代表入口已切。",
    )
    x.fault(
        "m3",
        "异步副本延迟",
        "只读入口已摘除 m3，m2 健康，余量满足当前请求。",
        "degraded",
        "读冗余和容量下降，写入正常。",
        "检查积压与回放进度。",
        "若唯一半同步确认者丢失，须另查降级策略与写延迟。",
    )
    x.fault(
        "m1",
        "同一写域出现两份主证据",
        "无隔离证明，两个成员都报告可写且接收写请求。",
        "split_brain_suspected",
        "可能发生数据分叉，保留冲突证据。",
        "升级值班，人工核对租约、事务位点及隔离。",
        "多主模式或不同分片各有写主不适用此判断。",
    )
    before = ["unknown"] * 3
    for i, (time, epoch, roles, channels, write, reads, probe, state) in enumerate(
        [
            (
                "09:59:00",
                7,
                ["primary", "replica", "replica"],
                ["m1>m2", "m1>m3"],
                "m1",
                {"m2": 70, "m3": 30},
                "成功",
                "healthy",
            ),
            ("10:01:00", 8, ["isolated", "replica", "replica"], [], "m1", {"m3": 100}, "超时", "failing_over"),
            ("10:01:10", 9, ["isolated", "primary", "replica"], ["m2>m3"], "m1", {"m3": 100}, "超时", "failing_over"),
            ("10:01:25", 9, ["isolated", "primary", "replica"], ["m2>m3"], "m2", {"m3": 100}, "成功", "degraded"),
            (
                "10:20:00",
                9,
                ["replica", "primary", "replica"],
                ["m2>m1", "m2>m3"],
                "m2",
                {"m1": 70, "m3": 30},
                "重同步完成",
                "healthy",
            ),
            (
                "11:00:00",
                10,
                ["primary", "replica", "replica"],
                ["m1>m2", "m1>m3"],
                "m1",
                {"m2": 70, "m3": 30},
                "人工回切验证成功",
                "healthy",
            ),
        ]
    ):
        t = "2026-12-20T" + time + "Z"
        if i:
            x.c["history"][-1]["valid_to"] = t
        event = "s01-switch-" + str(i)
        x.c["history"].append(
            dict(
                tenant="example",
                scope_type="cluster",
                scope_id="pool",
                generation="1",
                source="exercise",
                event_id=event,
                evidence_id=event + "-probe",
                role_epoch="term-" + str(epoch),
                observed_at=t,
                valid_from=t,
                valid_to=None,
                members=[dict(member=a, before=b, after=r) for a, b, r in zip(["m1", "m2", "m3"], before, roles)],
                replication=channels,
                write_route=write,
                read_weights=reads,
                probe=probe,
                state=state,
            )
        )
        before = roles
    x.finish()

    for multi in (False, True):
        x = new(
            "S03" if multi else "S02",
            "MySQL MGR · " + ("多主" if multi else "单主"),
            "组复制",
            "按组视图、ONLINE 成员、写策略及路由判断。三投票成员需要两票，组内消息不拆成两两复制边。",
            "MGR MGR-Q",
        )
        x.cluster(
            "mysql",
            "mys-group-replication",
            "multi_primary" if multi else "single_primary_group",
            "replicated",
            "multi_writer" if multi else "single_writer",
            "cluster",
            3,
            "group_replication",
            quorum_policy="majority",
        )
        for i, a in enumerate(["m1", "m2", "m3"]):
            primary = multi or i == 0
            x.db(a, "primary" if primary else "secondary", "rw" if primary else "ro", a)
            x.replica("cluster", "grp", a, "primary" if primary else "replica", True, member_state="ONLINE")
            if primary:
                x.route(a, weight=[40, 30, 30][i] if multi else 100)
        if multi:
            x.fault(
                "m2",
                "一个写节点下线",
                "新视图 2/3 成员在线，流量已迁移，提交正常。",
                "degraded",
                "写能力仍在，冲突率与容量需复核。",
                "确认组视图一致、事务重试和剩余容量。",
                "多个合法写主不触发单主冲突。",
            )
        else:
            x.fault(
                "m1",
                "网络分区",
                "m1 隔离，m2、m3 多数派已选主，但写入口仍指向 m1。",
                "failing_over",
                "写不可达，受影响入口需独立确认。",
                "检查组视图、Router、新主及客户端连接。",
                "组视图恢复不能证明业务已恢复。",
            )
        x.fault(
            "m3",
            "丢失多数派",
            "配置三票，仅余一票，实测所有写请求超时。",
            "unavailable",
            "无法完成新事务。",
            "核对分区与数据一致性，人工升级。",
            "现场两成员组失去一票也无法保有多数，未核实成员配置时返回待确认。",
        )
        x.finish()

    for dr in (False, True):
        x = new(
            "S05" if dr else "S04",
            "Oracle RAC · " + ("跨站 Data Guard" if dr else "共享数据库"),
            "站间日志传输" if dr else "共享存储",
            "一个 DB_UNIQUE_NAME 对应一个数据库资源，两 SID 共享卷。SCAN 到本地监听再到实例，服务首选策略与实际接流分离。",
            "RAC DG" if dr else "RAC",
        )
        for key, site in [("pool", "east"), ("standby", "west")] if dr else [("pool", "east")]:
            primary = key == "pool"
            x.cluster(
                "oracle",
                "ora-rac",
                "active_active",
                "shared_storage",
                "multi_instance",
                "service",
                2,
                "none",
                key,
                database_resource_ref="lab/ORD_" + site,
            )
            x.node(site + "Vol", "storage_volume", "共享数据卷 " + site, volume_kind="asm")
            x.node(site + "Asm", "storage_pool", "磁盘组 " + site, pool_kind="asm", failure_domain=site)
            x.edge(site + "Vol", "R137", site + "Asm")
            x.node(
                site + "Pdb",
                "logical_database",
                "业务 PDB " + site,
                logical_db_name="PDB_ORD",
                db_scope_ref="@" + key,
            )
            x.edge(key, "R074", site + "Pdb")
            for i in ("1", "2"):
                a = site + "Ora" + i
                zone = site + "-" + i
                x.db(a, "active" if primary else "standby", "rw" if primary else "dr", zone, key, instance_id=a)
                x.edge(a, "R112", site + "Vol")
                x.component(a + "Asm", "asm", "storage", zone, key, host=a + "Host")
                x.edge(a + "Asm", "HA12", site + "Vol")
                x.component(a + "Crs", "clusterware", "control", zone, key, host=a + "Host")
                if primary:
                    x.endpoint(a + "Listener", "本地监听 " + i, "oracle", 1521)
                    x.route(a + "Listener", weight=50, rule="R022")
                    x.route(a, a + "Listener")
        x.n["entry"]["values"]["endpoint_kind"] = "scan"
        if dr:
            x.edge(
                "pool",
                "VIEW06",
                "standby",
                replication_mode="async",
                replication_channel="redo",
                replication_scope="ORD",
                cross_site=True,
                role_epoch="term-7",
            )
            x.dr("pool", "R178")
            x.edge("dr", "R178", "standby", member_site="west", protection_role="standby", recovery_order=1)
            x.fault(
                "pool",
                "主站失联",
                "备站最近可恢复点滞后 20 秒，低于目标 60 秒。尚未确认旧主隔离及新站服务注册。",
                "failing_over",
                "可能满足 RPO，不能确认 RTO 或写恢复。",
                "核实隔离、日志应用、角色转换、服务注册及端到端事务。",
                "两个站点各有多个 SID 不能推导 SID 间一一复制。",
            )
        else:
            x.fault(
                "eastOra1",
                "单 SID 中断",
                "另一个实例接管服务并成功提交。",
                "degraded",
                "连接重建，容量下降。",
                "核对服务放置、会话重试、共享盘及互连。",
                "不能由单实例故障宣告整库故障。",
            )
            x.fault(
                "eastVol",
                "共享卷失效",
                "两实例均无法打开数据库，提交失败。",
                "unavailable",
                "共同故障域同时影响两个 SID。",
                "优先查 ASM、存储路径和磁盘组状态。",
                "如果只丢一个冗余路径且 I/O 正常，需降低影响级别。",
            )
        x.finish()

    x = new(
        "S06",
        "MySQL NDB · 双节点组",
        "分片与仲裁",
        "SQL 节点和管理节点均不计入数据副本数。每组两数据节点，组内分片互为主副本。",
        "NDB",
    )
    x.cluster(
        "mysql",
        "mys-cluster",
        "active_active",
        "sharded",
        "per_partition",
        "partition",
        2,
        "synchronous",
        replication_factor=2,
        shard_count=4,
    )
    for i in ("0", "1"):
        x.db("sql" + i, "active", "rw", "sql" + i, component_role="sql")
        x.route("sql" + i, weight=50)
        x.component("mg" + i, "ndb_mgmd", "control", "mg" + i)
        group = "ng" + i
        x.node(
            group,
            "cluster_node_group",
            "节点组 " + i,
            group_kind="ndb_node_group",
            replication_factor=2,
            min_available_replicas=1,
        )
        x.edge("pool", "HA04", group)
        x.watch(group, "VIEW10")
        for j in range(2):
            a = group + "d" + str(j)
            x.component(a, "ndbd", "storage", "rack" + str(j))
            x.edge(group, "HA05", a)
            for sql in ("sql0", "sql1"):
                x.edge(sql, "VIEW13", a)
        for j in range(2):
            unit = "frag" + str(int(i) + 2 * j)
            x.node(
                unit,
                "data_shard",
                "数据分区 " + unit,
                shard_type="ndb_fragment",
                partition_strategy="hash",
                replication_factor=2,
            )
            x.edge(group, "HA08", unit)
            for t in range(2):
                a = group + "d" + str(t)
                x.edge(unit, "HA16", a)
                x.replica("partition", unit, a, "primary" if j == t else "replica")
    x.fault(
        "ng0",
        "节点组 0 的两个节点全部丢失",
        "分区 0、2 已无副本，集群停止服务。",
        "unavailable",
        "其他组或 SQL 层存活也无法恢复完整数据。",
        "按节点组检查可用副本、仲裁和集群状态。",
        "每组各余一节点仍要确认仲裁，不能只数存活节点。",
    )
    x.finish()

    x = new(
        "S07",
        "TiDB · 多 Region 与 PD",
        "分区共识",
        "SQL 层横向扩展，PD 独立选举，TiKV 按 Region 选主。TiFlash 作为 Learner 单独评估。",
        "TIDB TIKV",
        "kubernetes",
    )
    x.cluster(
        "tidb",
        "tidb",
        "quorum",
        "sharded",
        "per_region",
        "region",
        2,
        "raft",
        consensus_protocol="raft",
        replication_factor=3,
    )
    for i in ("1", "2"):
        x.db("sql" + i, "active", "rw", "sql" + i, component_role="sql")
        x.route("sql" + i, weight=50)
    for i in ("1", "2", "3"):
        x.component("pd" + i, "pd", "control", "rack" + i)
        x.component("kv" + i, "tikv", "storage", "rack" + i)
        x.replica("cluster", "pd", "pd" + i, "leader" if i == "1" else "follower", True)
        for sql in ("sql1", "sql2"):
            for node in ("pd" + i, "kv" + i):
                x.edge(sql, "VIEW13", node)
    x.component("flash", "tiflash", "analytics", "rack4")
    x.edge("sql1", "VIEW13", "flash")
    x.watch("pd1", "VIEW03")
    for unit, leader in (("r100", "1"), ("r101", "2")):
        for i in ("1", "2", "3"):
            x.replica("region", unit, "kv" + i, "leader" if i == leader else "follower", True)
        x.replica("region", unit, "flash", "learner")
    x.fault(
        "kv1",
        "单 Store 不可达",
        "r100 正在选举，r101 仍有 Leader，两组均有两票。r100 上的提交超时。",
        "partial_failure",
        "只确认相关事务受损，跨 Region 事务按访问范围合并。",
        "核对 Leader 迁移、缺副本、PD 和 SQL 延迟。",
        "TiFlash 不补投票数，不能把 TiKV 整机标为唯一主。",
    )
    x.fault(
        "pd1",
        "PD 失去多数派",
        "PD 两成员失联，TSO 请求失败，新事务超时。",
        "unavailable",
        "本例需新时间戳的事务不可用。",
        "分开排查 PD、TSO 和 Region。",
        "仅 PD 单 Leader 切换不能推出所有数据丢失。",
    )
    x.finish()

    x = new(
        "S08",
        "Redis Cluster · 三分片六节点",
        "按槽接流",
        "稳定分片关联两个成员，槽范围单独登记。按键路由到对应主节点，集群发现入口只作引导。",
        "REDIS REDIS-C",
    )
    x.cache("red-cluster", 6, 3, "primary_replica", full_coverage_required=True)
    x.db("origin", "standalone", "rw", "origin", group=None)
    x.endpoint("fallback", "数据库回源入口", "mysql", 3306, "read")
    x.edge("svc", "R059", "origin", operation="read", condition="cache_miss")
    x.edge("si", "R188", "origin", operation="read", condition="cache_miss")
    x.edge("svc", "R146", "fallback")
    x.route("origin", "fallback", operation="read")
    for i, slots in enumerate(["0-5460", "5461-10922", "10923-16383"]):
        shard = "sh" + str(i)
        x.node(
            shard,
            "data_shard",
            "分片 " + shard,
            shard_type="redis_shard",
            partition_strategy="hash_slot",
            slot_ranges=slots,
            replication_factor=2,
        )
        x.edge("pool", "HA07", shard)
        x.watch(shard, "VIEW09")
        x.redis(shard + "p", "primary", shard, "rack" + str(i), slots)
        x.redis(shard + "r", "replica", shard, "rack" + str((i + 1) % 3))
        for a, role in [(shard + "p", "primary"), (shard + "r", "replica")]:
            x.edge(shard, "HA15", a)
            x.replica("shard", shard, a, role)
        x.replication(shard + "p", shard + "r", scope=shard, cache=True)
        x.route(shard + "p", rule="R197", scope=shard)
    x.fault(
        "sh0",
        "分片 0 主副本全失",
        "槽 0–5460 无可用副本，要求全覆盖，集群已返回 CLUSTERDOWN，写探测失败。",
        "unavailable",
        "本例全局写入中断，检查订单缓存回源是否造成数据库过载。",
        "检查同分片复制、主节点多数、完整槽覆盖及客户端拓扑刷新。",
        "允许不完整覆盖且其他槽实测正常时仅确认受损槽，不能用 1/3 估算请求损失。",
    )
    x.fault(
        "sh1p",
        "主节点下线",
        "其副本已获得授权并晋升，客户端拓扑刷新通过，读写成功。",
        "degraded",
        "该分片暂时只剩一个数据副本。",
        "核实任期、槽归属与副本重建。",
        "迁槽时同时观察到 MIGRATING 与 IMPORTING 不等于双主。",
    )
    x.finish()

    x = new(
        "S09",
        "Redis Sentinel · 容器与虚机",
        "哨兵选举",
        "一个逻辑主名称，一主一副本，三个独立哨兵。客观下线阈值和故障转移授权多数分别检查。",
        "SENTINEL",
    )
    x.cache("red-sentinel", 2, 1, "primary_replica", sentinel_master_name="session", quorum_policy="quorum=2/3")
    for i in ("1", "2", "3"):
        x.component("s" + i, "sentinel", "control", "zone" + i, association="HA02")
    x.redis("master", "primary", "session", "zone1", kind="container")
    x.redis("slave", "replica", "session", "zone2", kind="container")
    x.replication("master", "slave", scope="session", cache=True)
    x.route("master", rule="R197")
    x.fault(
        "s1",
        "仅余一个哨兵",
        "主库写入正常，达不到下线判定和授权条件。",
        "at_risk",
        "自动接管能力受损。",
        "恢复哨兵多数，核对复制偏移与候选优先级。",
        "控制面失效不直接等于缓存当前不可用。",
    )
    x.finish()

    x = new(
        "S10",
        "Kafka · 分区 Leader 与 ISR",
        "消息链路",
        "订单服务生产，履约服务消费。按 Topic 分区、ISR、acks 和消费积压分开计算。",
        "KAFKA",
    )
    x.node(
        "pool",
        "mq_cluster",
        "事件集群",
        mq_engine="kafka",
        mq_native_cluster_id="orders-bus",
        desired_replicas=3,
        ha_mode="quorum",
        data_distribution="sharded",
        write_policy="per_partition",
        role_scope="partition",
    )
    x.connect("svc R167 pool R170 topic")
    x.endpoint("bootstrap", "消息发现入口", "kafka", 9092)
    x.edge("svc", "R146", "bootstrap")
    x.edge("si", "R186", "pool")
    x.edge("ops", "R185", "pool")
    x.watch("pool", "VIEW05")
    x.node(
        "topic",
        "message_topic",
        "订单事件",
        partition_count=2,
        replication_factor=3,
        min_in_sync_replicas=2,
        mq_scope_ref="@pool",
    )
    x.node("worker", "application_service", "履约服务")
    x.group("wg", "worker", "host")
    x.instance("wi", "host")
    x.edge("svc", "R078", "topic", acks="all")
    x.edge("worker", "R080", "topic", consumer_group="fulfill")
    x.connect("biz R005 worker R011 wg R012 wi R043 workerHost")
    x.host("workerHost", "zone4")
    for i in ("1", "2"):
        a = "topic-p" + i
        x.node(a, "data_shard", "订单分区 " + i, shard_type="partition", range_ref="@topic", replication_factor=3)
        x.n[a]["projection_only"] = True
        x.edge("pool", "VIEW15", a, topic_ref="topic", partition=i)
    for i in ("1", "2", "3"):
        x.component("controller" + i, "kafka_controller", "control", "zone" + i, association="HA03")
        x.replica("cluster", "controllers", "controller" + i, "leader" if i == "1" else "follower", True)
    for i in ("1", "2", "3"):
        a = "broker" + i
        x.node(
            a,
            "mq_broker",
            "消息节点 " + i,
            mq_native_cluster_id="orders-bus",
            broker_native_id=i,
            broker_generation="1",
            runtime_kind="host",
        )
        x.edge("pool", "R169", a)
        x.watch(a, "VIEW08")
        x.edge(a, "R171", x.host(a + "Host", "zone" + i))
        if i in ("1", "2"):
            x.route(a, "bootstrap", rule="VIEW14", operation="produce", scope="topic-p" + i)
        for j in ("1", "2"):
            x.replica(
                "partition", "topic-p" + j, a, "leader" if i == j else "follower", in_isr=True, topic_ref="topic"
            )
    x.fault(
        "broker1",
        "分区 p1 的 ISR 缩至 1",
        "p1 低于 min ISR 2，acks=all 的生产请求失败。p2 正常。",
        "partial_failure",
        "涉及 p1 的订单事件写入受损，履约积压需单独确认。",
        "核对 Leader、ISR、生产确认及消费组偏移。",
        "Leader 存活不能证明该写策略可用，已有消息可能仍可读。",
    )
    x.finish()

    x = new(
        "S11",
        "PostgreSQL · 跨站流复制",
        "有向复制",
        "读副本可读不等于可提升。流复制健康、WAL 重放差距、备站容量与接管授权逐项核实。",
        "PG",
    )
    x.cluster(
        "postgresql",
        "pgs-streaming-replication",
        "active_standby",
        "replicated",
        "single_writer",
        "cluster",
        2,
        failover_policy_ref="policy-s11",
    )
    x.db("pg1", "primary", "rw", "east-a")
    x.db("pg2", "standby", "ro", "west-a", promotion_eligible=True)
    x.replication("pg1", "pg2", cross=True)
    x.route("pg1")
    x.dr("pool", "R178")
    x.edge("dr", "R179", "pg2", member_site="west", recovery_order=1)
    x.fault(
        "pg2",
        "跨站重放中断",
        "最新可恢复点退化到故障时刻前 180 秒，超过 60 秒目标，当前主库正常。",
        "at_risk",
        "业务仍可写，灾备恢复点不达标。",
        "核对 WAL 发送、接收和重放位置及链路，阻止自动提升。",
        "只看网络 RTT 不足以计算 RPO。",
    )
    x.finish()

    x = new(
        "S12",
        "MongoDB · 副本集与仲裁",
        "投票与数据",
        "两数据成员加一个 Arbiter，投票成员和可存储、可确认写入的数据成员分别统计。",
        "MONGO",
    )
    x.cluster(
        "mongodb",
        "mgo-replicaset",
        "quorum",
        "replicated",
        "single_writer",
        "cluster",
        3,
        "replica_set",
        quorum_policy="majority",
    )
    for a, role, access in (("mongo1", "primary", "rw"), ("mongo2", "secondary", "ro"), ("arb", "arbiter", "voting")):
        x.db(a, role, access, a)
        x.replica("cluster", "rs0", a, role, True, data_bearing=a != "arb")
    x.route("mongo1")
    x.replication("mongo1", "mongo2", scope="rs0")
    x.fault(
        "mongo2",
        "唯一数据副本离线",
        "主与仲裁可见，要求两个数据成员确认的写请求超时。",
        "partial_failure",
        "有选举票数不保证目标写关注级别达标。",
        "区分写确认要求，核实复制和应用超时。",
        "仲裁成员不作为读目标和可提升数据副本。",
    )
    x.finish()

    x = new(
        "S13",
        "Galera · 多活写入",
        "多主协同",
        "多写能力与路由策略分开，按 Primary Component、节点同步状态和提交探针判断。",
        "GALERA",
    )
    x.cluster(
        "mysql",
        "mys-galera",
        "multi_primary",
        "replicated",
        "multi_writer",
        "cluster",
        3,
        "wsrep",
        quorum_policy="majority",
    )
    for i in range(3):
        a = "g" + str(i + 1)
        x.db(a, "active", "rw", a)
        x.route(a, weight=[50, 50, 0][i])
        x.replica("cluster", "component", a, "active", True, member_state="Synced")
    x.fault(
        "g3",
        "零权重节点进入重同步",
        "其余两节点处于 Primary Component 且 Synced，提交成功。",
        "degraded",
        "冗余下降，不把未接流节点计为直接业务中断。",
        "查看流控、状态传输及冲突重试。",
        "若流控已影响整个组的延迟，需要提升业务告警。",
    )
    x.finish()

    x = new(
        "S14",
        "Kubernetes · 无状态多副本",
        "应用接流",
        "从工作负载追到 Pod 代次、节点、ECS 和公有云平台。按 Ready、实际流量与替换进度评估。",
        "K8S",
        "kubernetes",
    )
    uid = "s14-k8s"
    x.n["work"]["values"]["desired_replicas"] = 2
    x.instance("si2", "kubernetes", pod_uid="s14-pod-2", cluster_uid=uid, namespace_uid=uid + "-ns")
    x.node("kn2", "k8s_node", "工作节点 2", cluster_uid=uid, node_uid="s14-node-2", node_name="node-2")
    x.connect("dg R012 si2 R037 kn2 R036 kc")
    x.edge("work", "R034", "si2")
    x.edge("kn2", "R038", x.host("ecs2", "cloud-b", "cloud_instance"))
    next(e for e in x.e if e["rule"] == "R024")["props"]["weight_percent"] = 50
    x.edge("front", "R024", "si2", weight_percent=50, operation="submit")
    x.fault(
        "kn",
        "云节点退出",
        "si2 已接收全部流量，Ready 1/2，满足最低 1，成功率正常。",
        "degraded",
        "容量冗余下降。",
        "核对替换 Pod 新 UID、调度与实际接流。",
        "成员存在不能证明 Ready，缺健康观测不得自动抑制。",
    )
    x.finish()

    x = new(
        "S15",
        "VIP · 负载均衡主备",
        "入口接管",
        "单 VIP 归属是有时效的控制面事实。确认租约、探测、配置同步和实际转发。",
        "",
    )
    x.node("lb", "lb_cluster", "入口 HA 对", replicas=2, ha_mode="active_standby", failover_policy_ref="vip-policy")
    x.edge("front", "R025", "lb")
    x.watch("lb", "VIEW07")
    for i, a in enumerate(("lbA", "lbB")):
        x.node(
            a,
            "lb_instance",
            "代理 " + a,
            lb_role="standby-node" if i else "primary-node",
            ha_role="passive" if i else "active",
            failure_domain=a,
        )
        x.edge("lb", "R082", a)
        x.edge(a, "R083", x.host(a + "Host", a))
        x.edge("front", "VIEW11", a, weight_percent=0 if i else 100, operation="vip", role_epoch="term-7")
    x.fault(
        "lbA",
        "VIP 漂移",
        "租约已切至 lbB，入口探测与真实业务均成功。",
        "degraded",
        "已恢复服务，失去备用能力。",
        "核对邻居表、VIP 唯一归属和连接错误。",
        "角色变化但 VIP 未漂移时仍属切换中。",
    )
    x.finish()

    x = new(
        "S16",
        "蓝绿发布 · 两站点双活",
        "部署与保护",
        "同一应用的蓝绿组同时可用。槽位、站点、接流比例和保护范围独立记录。",
        "",
    )
    x.n["dg"]["proposed"].update(ha_mode="active_active", role_scope="deployment")
    x.group("green", "svc", "container", "west", "active", "green")
    x.n["green"]["proposed"].update(ha_mode="active_active", role_scope="deployment")
    x.instance("westSI", "container", "west", container_native_id="s16-box")
    x.node("box", "container", "西站容器", runtime_type="docker", container_native_id="s16-box")
    x.host("westVM", "west-b", "virtual_machine")
    x.connect("svc R011 green R012 westSI R041 box R042 westVM")
    for e in x.e:
        if e["rule"] in ("R023", "R024"):
            e["props"]["weight_percent"] = 90
    x.edge("front", "R023", "green", weight_percent=10, operation="submit")
    x.edge("front", "R024", "westSI", weight_percent=10, operation="submit")
    x.node(
        "dr",
        "dr_protection_group",
        "应用双活保护范围",
        dr_strategy="active_active",
        rpo_seconds=30,
        rto_seconds=300,
        recovery_scope="orders/east-west",
        protected_service_ref=x.n["svc"]["values"]["application_service_code"],
    )
    x.edge("ops", "R184", "dr")
    x.edge("dr", "R177", "dg", member_site="east", recovery_order=1)
    x.edge("dr", "R177", "green", member_site="west", recovery_order=1)
    x.fault(
        "green",
        "绿组请求超时",
        "绿组权重 10%，蓝组成功，绿组提交错误升高。",
        "partial_failure",
        "绿组路径受损，实际错误率按请求计量，不用权重估算损失。",
        "人工核实蓝组余量和配置版本，再评估回切。",
        "组和副本两层权重不能相加。",
    )
    x.finish()

    x = new(
        "S17",
        "共享云 · 托管数据库与缓存",
        "可见边界",
        "云服务内部成员不可见时，以云实例和平台为终点。无内部主备证据，不生成虚拟成员。",
        "",
    )
    x.db("rds", None, "rw", "cloud-a", group=None, carrier="managed")
    x.connect("svc R059 rds")
    x.connect("si R188 rds")
    x.endpoint("entry", "托管数据库入口", "mysql", 3306)
    x.edge("svc", "R146", "entry")
    x.route("rds")
    x.node(
        "managed", "cache", "托管会话缓存", run_mode="cloud-managed", region="cloud-1", instance_id="managed-session"
    )
    x.connect("svc R060 managed R069 cloud")
    x.connect("si R189 managed")
    x.watch("managed", "R155")
    x.endpoint("session", "托管缓存入口", "redis", 6379)
    x.edge("svc", "R146", "session")
    x.route("managed", "session", rule="R029")
    x.fault(
        "managed",
        "厂商内部切换通知",
        "只有公告，缺应用错误与外部探测。",
        "unknown",
        "无法从厂商内部事件确认业务影响。",
        "读取厂商状态、连接池错误和缓存回源量。",
        "缺少不可见宿主不属于必补关系。",
    )
    x.finish()

    x = new(
        "S18",
        "私有云与 HCI · 共同故障域",
        "宿主与存储",
        "双节点表面分离，实际位于同一物理宿主。管理平台、计算集群与放置关系不得重复计数。",
        "MYSQL",
    )
    x.cluster(
        "mysql",
        "mys-replication",
        "primary_replica",
        "replicated",
        "single_writer",
        "cluster",
        2,
        failure_domain_policy="host",
    )
    x.node("hci", "cluster", "HCI 计算集群", cluster_type="hci", cluster_uid="s18-hci")
    x.node("fabric", "platform", "HCI 平台", platform_type="hci")
    x.node("private", "platform", "私有云租户", platform_type="private_cloud")
    x.host("physical", "rack-a")
    x.connect("physical R046 hci R048 fabric")
    x.edge("private", "R129", "hci")
    x.node("hciPool", "storage_pool", "融合存储池", pool_kind="hci", failure_domain="rack-a")
    x.edge("hciPool", "R139", "hci")
    x.edge("hciPool", "R138", "physical")
    for i in ("1", "2"):
        a = "sql" + i
        x.node(
            a,
            "database",
            "MySQL " + i,
            db_name="orders",
            db_type="mysql",
            ha_role="primary" if i == "1" else "replica",
            database_role="rw" if i == "1" else "ro",
            failure_domain="rack-a",
            run_mode="vm",
        )
        x.node(
            a + "Vm",
            "host",
            "HCI 虚机 " + i,
            host_kind="virtual_machine",
            hypervisor_type="hci",
            failure_domain="rack-a",
            vm_uuid=str(uuid.uuid5(NS, "s18-" + a)),
        )
        x.connect(f"pool R063 {a} R065 {a}Vm R045 physical")
        x.edge(a + "Vm", "R047", "private")
        x.node(a + "Vol", "storage_volume", "数据卷 " + a, volume_kind="virtual_disk")
        x.connect(f"{a} R112 {a}Vol R137 hciPool")
    x.replication("sql1", "sql2")
    x.route("sql1")
    x.fault(
        "physical",
        "单宿主故障",
        "两个数据库成员均在该宿主，未观测到重调度，写探针失败。",
        "unavailable",
        "同源事件同时移除两个副本，订单写入中断。",
        "检查虚机 HA 重启结果、共享存储和反亲和策略。",
        "不能在两条故障路径上分别假定另一个成员仍健康。",
    )
    x.finish()

    x = new(
        "S19",
        "Redis · K8s 与托管集群",
        "跨运行载体",
        "展示节点可见的托管 Kubernetes 缓存。核实实际工作负载和 Pod UID。仅拓扑服务可见时改用 S17。",
        "K8S REDIS",
        "kubernetes",
    )
    x.cache("red-sentinel", 2, 1, "primary_replica", sentinel_master_name="session", run_mode="kubernetes")
    x.edge("pool", "R196", "cloud")
    x.redis("primary", "primary", "session", "cloud-a", kind="kubernetes")
    x.redis("replica", "replica", "session", "cloud-b", kind="kubernetes")
    x.node("kn2", "k8s_node", "缓存工作节点", cluster_uid="s19-k8s", node_uid="s19-node2", node_name="s19-kn2")
    x.edge("kn2", "R036", "kc")
    x.edge("kn2", "R038", x.host("ecs2", "cloud-b", "cloud_instance"))
    next(e for e in x.e if e["rule"] == "R195" and e["src"] == "replica")["dst"] = "kn2"
    x.replication("primary", "replica", scope="session", cache=True)
    x.route("primary", rule="R197")
    x.node("pvc", "storage_volume", "缓存持久化卷", volume_kind="pvc", pvc_uid="s19-pvc")
    x.edge("primary", "R200", "pvc")
    x.fault(
        "primary",
        "旧副本终止，新代次出现",
        "旧 Pod UID 与新 UID 不同，调度更新到达，主角色与入口确认尚未到达。",
        "unknown",
        "角色和路由待核对，禁止旧 Pod 继续参与健康计数。",
        "核对 StatefulSet、实际 UID、Sentinel 与读写探测。",
        "重用同名 Pod 不会继承上个代次的主角色。",
    )
    x.finish()

    x = new(
        "S20",
        "IDC · 独立数据库与缓存",
        "单点基线",
        "应用经两个实际入口分别访问独立数据库与缓存。无主从与仲裁，不创建单成员占位集群。",
        "",
    )
    x.db("db", "standalone", "rw", "east-a", group=None)
    x.endpoint("entry", "数据库入口", "mysql", 3306)
    x.connect("svc R059 db")
    x.connect("si R188 db")
    x.edge("svc", "R146", "entry")
    x.route("db")
    x.node("local", "cache", "独立缓存", run_mode="host", ha_role="standalone", engine="redis")
    x.endpoint("session", "缓存入口", "redis", 6379)
    x.connect("svc R060 local")
    x.connect("si R189 local")
    x.edge("local", "R066", x.host("cacheHost", "east-b"))
    x.watch("local", "R155")
    x.edge("svc", "R146", "session")
    x.route("local", "session", rule="R029")
    x.fault(
        "db",
        "数据库停机",
        "唯一写路径不可用，读取缓存命中正常，提交失败。",
        "unavailable",
        "订单写入不可用，缓存命中不能证明写成功。",
        "验证数据库恢复点、应用重连和提交结果。",
        "部分读可用不能视作全业务中断。",
    )
    x.fault(
        "local",
        "缓存停机",
        "应用已回源，数据库尚有余量，订单提交正常但延迟升高。",
        "degraded",
        "回源增加数据库压力。",
        "观察回源率、数据库延迟和连接池。",
        "硬依赖的会话缓存故障需按登录等操作重新评估。",
    )
    x.finish()

    x = new(
        "S21",
        "MySQL · 分库分片与代理",
        "代理路由",
        "一个逻辑访问集群，两个独立单写分片。代理进程运行在独立容器，配置组件运行在 Kubernetes。前端和分片后端分别记录入口。",
        "MYSQL K8S",
        "kubernetes",
    )
    x.cluster(
        "mysql", "other", "primary_replica", "sharded", "per_shard", "shard", 4, shard_count=2, replication_factor=2
    )
    x.node(
        "config",
        "cluster_component",
        "路由配置组件",
        component_type="route_config",
        component_role="control",
        runtime_kind="kubernetes",
        pod_uid="s21-config-pod",
        object_generation="1",
    )
    x.connect("pool HA01 config HA11 kn")
    x.node(
        "proxy",
        "cluster_component",
        "分片代理",
        component_type="sql_proxy",
        component_role="proxy",
        runtime_kind="container",
        container_native_id="s21-router",
        object_generation="1",
    )
    x.node("box", "container", "代理容器", runtime_type="docker", container_native_id="s21-router")
    x.host("routerVM", "east-r", "virtual_machine")
    x.connect("pool HA01 proxy HA10 box R042 routerVM")
    x.edge("proxy", "VIEW12", "config", operation="refresh")
    x.route("proxy", rule="HA13")
    for i in ("0", "1"):
        unit = "part" + i
        x.node(
            unit,
            "data_shard",
            "订单分片 " + i,
            shard_type="partition",
            partition_strategy="hash",
            replication_factor=2,
            range_ref="order-hash-" + i,
        )
        x.edge("pool", "HA06", unit)
        for suffix, role, access in [("p", "primary", "rw"), ("r", "replica", "ro")]:
            a = unit + suffix
            x.db(a, role, access, "east-" + suffix + i, shard_scope=unit)
            x.edge(unit, "HA14", a)
            x.replica("shard", unit, a, role)
        x.replication(unit + "p", unit + "r", scope=unit)
        x.route(unit + "p", operation="backend_write", scope=unit, via="proxy")
    x.fault(
        "part0p",
        "分片 0 写主隔离",
        "只读副本可查，未取得提升授权。分片 1 仍能提交。",
        "read_only",
        "分片 0 仅能读取，跨分片写操作需独立检查。",
        "核对事务位置、写租约和代理路由版本。",
        "分片 1 的写主不能接管分片 0 的数据。",
    )
    x.fault(
        "proxy",
        "唯一代理进程退出",
        "后端分片均健康，唯一应用入口全部连接失败。",
        "unavailable",
        "该应用无法访问两个分片。",
        "核对代理、容器、虚机与宿主的共同依赖，评估代理高可用。",
        "配置服务暂时不可达时若缓存路由仍有效，可能只影响后续变更。",
    )
    x.finish()
