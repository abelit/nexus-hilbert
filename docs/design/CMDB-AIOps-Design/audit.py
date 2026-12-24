"""Offline, read-only audit. Usage: python3 audit.py 'cmdb-export(2).json' > result.json"""
import json,sys,itertools,pathlib,collections
def missing(x):
    return x is None or x==[] or x=={} or (isinstance(x,str) and (not x.strip() or x=='***'))
def run(d,s):
    A=d['attribute_dictionary']
    m={x['name']:x for x in d['models']}
    b={k:{a['name']:a for a in v['attributes']} for k,v in m.items()}
    C=d['sample_data']['cis']
    c={i['id']:i for i in C}
    R=d['model_relations']
    E=d['sample_data']['relations']
    sign=lambda a:(a['parent_model'],a['relation_type'],a['child_model'])
    r={sign(a):a for a in R}
    def dead(k):return bool(A.get(k,{}).get('attribute_deleted'))
    def props(i):return i['attributes']
    if len(m)!=len(d['models']) or len(c)!=len(C) or len(r)!=len(R) or len({e['id'] for e in E})!=len(E):
        raise ValueError('重复模型名、CI ID、规则三元组或关系 ID，需人工复核')
    defects=collections.defaultdict(list)
    req=[];bad=[];refs=collections.Counter();seen=collections.defaultdict(list);uk=collections.defaultdict(list)
    review=[];raw_blank=0;bool_int=0;masked=0
    for i in C:
        g=i['model'];p=props(i);i_id=i['id']
        if g not in m:
            defects['unknown_models'].append(i_id);continue
        for k,a in b[g].items():
            if a.get('required') and missing(p.get(k)):req.append([i_id,g,k])
        for k,z in p.items():
            if k not in b[g] or k not in A:
                defects['unbound'].append([i_id,k]);continue
            a=A[k]
            if z=='':raw_blank+=1
            if z=='***':masked+=1
            if missing(z):continue
            if a['type']=='boolean' and type(z)==int and z in [0,1]:bool_int+=1
            for v in z if isinstance(z,list) else [z]:
                if missing(v):continue
                if a.get('choice') and str(v) not in a['choice']:
                    choice=s['exceptions'].get(k,{}).get(str(v))
                    bad.append(dict(ci=i_id,model=g,field=k,raw=v if choice else '[未列出的值已隐藏]',suggestion=choice,decision='review'))
                ref=a.get('reference_type')
                if ref:
                    t=c.get(v);status='not_in_sample' if not t else 'same_model' if t['model']==ref else 'check_type'
                    refs[status]+=1
                    if status!='same_model':review.append([i_id,k,ref,status])
        if not missing(p.get('uuid')):seen[str(p['uuid'])].append(i_id)
        v=p.get(m[g]['unique_key'])
        if not missing(v):uk[g,str(v)].append(i_id)
    groups=[]
    for ids in seen.values():
        if len(ids)>1:
            diff=set()
            for i,j in itertools.combinations(ids,2):
                a,h=props(c[i]),props(c[j]);diff.update(k for k in a.keys()&h.keys() if a[k]!=h[k])
            groups.append(dict(ids=ids,models=[c[j]['model'] for j in ids],conflicting_shared_fields=sorted(diff),decision='hold'))
    edges=[];problems=[];by=collections.Counter();card=collections.defaultdict(set)
    for t in R:
        pair=[(t[p+'_model'],k) for p in ('parent','child') for k in t[p+'_match_attributes']]
        u=[(x,k) for x,k in pair if k not in b.get(x,{})];de=[k for x,k in pair if dead(k)]
        if u or de:problems.append(dict(rule=t['id'],unbound=u,deleted=sorted(set(de))))
    for e in E:
        x,y=e['first_ci'],e['second_ci']
        a,h=x['id'],y['id'];k=e['relation_type'];t=r.get((x['model'],k,y['model']))
        if a not in c or h not in c or c[a]['model']!=x['model'] or c[h]['model']!=y['model']:state='bad_endpoint'
        elif not t:state='no_rule'
        else:
            l=t['parent_match_attributes'];o=t['child_match_attributes']
            pairs=[(props(c[a]).get(j),props(c[h]).get(f)) for j,f in zip(l,o)]
            state='missing' if len(l)!=len(o) or not pairs or any(missing(z) for p in pairs for z in p) else 'equal' if all(u==v for u,v in pairs) else 'unequal'
            if t['constraint'] in ['one2many','one2one']:card[t['id'],'dst',h].add(a)
            if t['constraint']=='one2one':card[t['id'],'src',a].add(h)
        by[state]+=1
        edges.append(dict(id=e['id'],src=a,dst=h,type=k,rule=t['id'] if t else None,comparison=state,decision='retain_for_review'))
    summary=dict(models=len(m),cis_reported=sum(q['instance_count'] for q in m.values()),rules=len(R),edges_reported=d['meta']['counts']['ci_relations'],edges_summed=sum(t['instance_count'] for t in R),dictionary=len(A),bindings=sum(len(x) for x in b.values()),direct=sum('inherited_from' not in x for g in b.values() for x in g.values()),deleted_fields=sum(map(dead,A)),deleted_bindings=sum(dead(k) for g in b.values() for k in g),broken_keys=sum(dead(i['unique_key']) for i in m.values()),affected_rows=sum(i['instance_count'] for i in m.values() if dead(i['unique_key'])),unbound_rules=sum(bool(i['unbound']) for i in problems),deleted_rules=sum(bool(i['deleted']) for i in problems),sample_cis=len(C),sample_edges=len(E),empty_strings=raw_blank,masked=masked,integer_booleans=bool_int,uuid_collision_groups=len(groups),bad_enum=len(bad),missing_required=len(req),ref_counts=refs,comparisons=by,missing_edge_metadata={k:sum(missing(e.get(k)) for e in E) for k in ['confidence','stance','observed_at']},sources=collections.Counter(e['evidence_source'] for e in E))
    return dict(mode='audit_only',snapshot=d['meta']['exported_at'],summary=summary,uuid_review=groups,duplicate_keys_within_model=[v for v in uk.values() if len(v)>1],enum_review=bad,missing_required=req,reference_review=review,problem_rules=problems,edge_review=edges,cardinality_review=[list(k)+[len(v)] for k,v in card.items() if len(v)>1],additional=defects)
if __name__=='__main__':
    s=json.loads(pathlib.Path(__file__).with_name('cmdb-v2.json').read_text(encoding='utf-8'))
    data=json.loads(pathlib.Path(sys.argv[1]).read_text(encoding='utf-8-sig'))
    print(json.dumps(run(data,s),ensure_ascii=False,indent=2))
