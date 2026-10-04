package controller

import (
	"context"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func TestStageMembersNotifyExactProjectIncarnation(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "current-project"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
	r := &ProjectReconciler{SettlementReader: api}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: tidev1.ScopeRef{Kind: "Stage", Name: "parent", UID: "parent-uid"}}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace}, Spec: tidev1.TaskSpec{ProjectRef: &ref, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid"}}}
	for _, requests := range [][]reconcile.Request{
		r.stageToProject(ctx, stage),
		r.taskToProject(ctx, task),
	} {
		if len(requests) != 1 || requests[0].Namespace != project.Namespace || requests[0].Name != project.Name {
			t.Fatal("native member did not notify Project", requests)
		}
	}
	stage.Spec.ProjectRef.UID = "old-project"
	task.Spec.ProjectRef.UID = "old-project"
	if len(r.stageToProject(ctx, stage)) != 0 || len(r.taskToProject(ctx, task)) != 0 {
		t.Fatal("old member notified replacement Project")
	}
}
