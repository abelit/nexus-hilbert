// Package alertbinding is the application-service entry for the Alertmanager
// -> Yida form bindings. It is a thin seam over the biz use case: transport
// DTOs and routing live in server/alertbinding.
package alertbinding

import biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"

type Service struct {
	*biz.Usecase
}

func New(uc *biz.Usecase) *Service { return &Service{Usecase: uc} }
