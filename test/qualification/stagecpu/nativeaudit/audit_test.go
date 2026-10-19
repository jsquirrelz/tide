package nativeaudit

import (
 "context"
 "testing"
)

func TestMissingEvidenceCannotPass(t *testing.T) {
 r := Audit(context.Background(), nil, Snapshot{})
 if r.Pass || len(r.Errors)==0 {t.Fatal("absent authoritative evidence passed",r)}
}

func TestTemporalRequiresOriginalPodOverlapAndJoin(t *testing.T) {
 good := []Role{{Kind:"executor", OwnerUID:"a", ID:"a1", JobUID:"ja", PodUID:"pa", Started:10, Finished:30}, {Kind:"executor",OwnerUID:"b",ID:"b1",JobUID:"jb",PodUID:"pb",Started:20,Finished:40}, {Kind:"executor",OwnerUID:"join",ID:"j1",JobUID:"jj",PodUID:"pj",Started:60,Finished:70,Requested:51,Reserved:52,Dispatched:53,Prerequisites:[]Prerequisite{{OwnerUID:"a",ExecutionID:"check-a",Accepted:49},{OwnerUID:"b",ExecutionID:"check-b",Accepted:50}}}}
 if err:=CheckTemporal(good);err!=nil {t.Fatal(err)}
 for _,fault:=range []string{"missing pod","zero overlap","early join","same pod","missing prerequisite identity"} {t.Run(fault,func(t *testing.T){
  roles:=append([]Role(nil),good...)
  switch fault {case "missing pod":roles[0].PodUID="";case "zero overlap":roles[1].Started=31;case "early join":roles[2].Requested=49;case "same pod":roles[1].PodUID=roles[0].PodUID;case "missing prerequisite identity":roles[2].Prerequisites=[]Prerequisite{{Accepted:50}}}
  if CheckTemporal(roles)==nil {t.Fatal("fault passed")}
 })}
}
