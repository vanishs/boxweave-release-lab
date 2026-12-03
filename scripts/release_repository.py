"""Explicit immutable repository identity for isolated preparation acceptance.

Production entrypoints always use PRODUCTION. The alternate target can only
be constructed from a reviewed, named isolated fixture configuration. It is
not selected through an environment variable and cannot target production.
"""
from dataclasses import dataclass
import re

import release_version_plan as policy


@dataclass(frozen=True)
class Repository:
    name: str
    id: int
    isolated: bool

    def __post_init__(self):
        policy.require(isinstance(self.name,str) and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9][A-Za-z0-9._-]{0,99}",self.name)
                       and type(self.id) is int and self.id>0 and type(self.isolated) is bool,
                       "invalid repository identity")
        same_name=self.name.lower()=="vanishs/boxweave"
        same_id=self.id==1428014084
        policy.require((not self.isolated and same_name and same_id)
                       or (self.isolated and not same_name and not same_id),
                       "isolated identity cannot alias production")

    @property
    def api(self):
        return "https://api.github.com/repos/"+self.name+"/"

    def verify(self,record,*,write=False):
        policy.require(record.get("full_name")==self.name and record.get("id")==self.id
                       and (not write or record.get("permissions",{}).get("push") is True),
                       "repository identity or scoped access not established")

    def plan_identity(self):
        return {"name":self.name,"id":self.id,"isolated":self.isolated}


PRODUCTION=Repository("vanishs/boxweave",1428014084,False)


def isolated_config(value):
    policy.require(isinstance(value,dict) and set(value)=={"format","repository","repository_id","reviewed_by","purpose"}
                   and type(value["format"]) is int and value["format"]==1
                   and value["purpose"]=="ISOLATED_RELEASE_ACCEPTANCE"
                   and isinstance(value["reviewed_by"],str) and 0<len(value["reviewed_by"])<=100,
                   "reviewed isolated fixture configuration required")
    return Repository(value["repository"],value["repository_id"],True)


def require_plan(plan,target):
    policy.require(plan.get("repository_identity",PRODUCTION.plan_identity())==target.plan_identity(),
                   "intent repository identity differs from adapter")
