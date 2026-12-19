/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1alpha1 "github.com/parsaeisa/ai-agent-operator/api/v1alpha1"
)

// AIAgentReconciler reconciles a AIAgent object
type AIAgentReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// کلاینت اختصاصی برای ارتباط با سرور NATS
	NatsAdminClient NatsClientInterface 
}

// +kubebuilder:rbac:groups=ai.trivago.com,resources=aiagents,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=ai.trivago.com,resources=aiagents/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=ai.trivago.com,resources=aiagents/finalizers,verbs=update

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the AIAgent object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.25.0/pkg/reconcile

func (r *AIAgentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	// ۱. خواندن آبجکت AIAgent از کلاستر
	var agent aiv1alpha1.AIAgent
	if err := r.Get(ctx, req.NamespacedName, &agent); err != nil {
		if apierrors.IsNotFound(err) {
			// اگر منبع حذف شده باشد، نیازی به کار اضافه نیست (مگر اینکه Finalizer داشته باشیم)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	// ۲. مدیریت حذف منابع خارجی (مثل NATS Stream) با استفاده از Finalizer
	const finalizerName = "ai.trivago.com/finalizer"
	if !agent.ObjectMeta.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&agent, finalizerName) {
			// پاک کردن Stream از سرور NATS قبل از حذف کامل آبجکت کوبرنتیز
			if err := r.NatsAdminClient.DeleteStream(agent.Spec.NatsStream); err != nil {
				return ctrl.Result{}, err
			}
			controllerutil.RemoveFinalizer(&agent, finalizerName)
			if err := r.Update(ctx, &agent); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	// اضافه کردن Finalizer اگر وجود ندارد
	if !controllerutil.ContainsFinalizer(&agent, finalizerName) {
		controllerutil.AddFinalizer(&agent, finalizerName)
		if err := r.Update(ctx, &agent); err != nil {
			return ctrl.Result{}, err
		}
	}

	// ۳. همگام‌سازی منبع خارجی (ساخت یا آپدیت Stream در NATS)
	if err := r.NatsAdminClient.EnsureStreamExists(agent.Spec.NatsStream); err != nil {
		logger.Error(err, "Failed to configure NATS stream")
		return ctrl.Result{}, err
	}

	// ۴. ساخت یا آپدیت کردن Deployment در کوبرنتیز (Idempotent)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      agent.Name + "-worker",
			Namespace: agent.Namespace,
		},
	}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, deploy, func() error {
		// تنظیم مالکیت (OwnerReference) تا با حذف AIAgent، این Deployment هم خودکار حذف شود
		if err := controllerutil.SetControllerReference(&agent, deploy, r.Scheme); err != nil {
			return err
		}

		deploy.Spec.Replicas = agent.Spec.Replicas
		deploy.Spec.Selector = &metav1.LabelSelector{
			MatchLabels: map[string]string{"app": agent.Name},
		}
		deploy.Spec.Template = corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": agent.Name}},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{
					Name:  "agent-runtime",
					Image: "trivago/ai-agent-runner:v1.2",
					Env: []corev1.EnvVar{
						{Name: "MODEL_NAME", Value: agent.Spec.ModelName},
						{Name: "NATS_STREAM", Value: agent.Spec.NatsStream},
					},
				}},
			},
		}
		return nil
	})
	if err != nil {
		return ctrl.Result{}, err
	}

	// ۵. به‌روزرسانی بخش Status در CRD تا کاربر وضعیت را ببیند
	agent.Status.ReadyReplicas = deploy.Status.ReadyReplicas
	agent.Status.Phase = "Running"
	if err := r.Status().Update(ctx, &agent); err != nil {
		return ctrl.Result{}, err
	}

	return ctrl.Result{}, nil
}


// SetupWithManager sets up the controller with the Manager.
// SetupWithManager مشخص می‌کند کنترلر باید حواسش به چه منابعی باشد
func (r *AIAgentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&aiv1alpha1.AIAgent{}). // منبع اصلی
		Owns(&appsv1.Deployment{}). // اگر کسی دستی Deployment را تغییر داد، دوباره Reconcile اجرا شود
		Complete(r)
}
