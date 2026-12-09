package api

import "context"

// CustomerCenterService wraps /customer_center, the project's one Customer Center configuration.
type CustomerCenterService struct{ c *Client }

func customerCenterLocales(locales []string) *[]string {
	if len(locales) == 0 {
		return nil
	}
	return &locales
}

func (s *CustomerCenterService) Get(ctx context.Context, projectID string, locales []string) (*CustomerCenter, error) {
	return s.c.GetProjectCustomerCenter(ctx, projectID, &GetProjectCustomerCenterParams{Locales: customerCenterLocales(locales)})
}

func (s *CustomerCenterService) Update(ctx context.Context, projectID string, body UpdateProjectCustomerCenterRequest, locales []string) (*CustomerCenter, error) {
	return s.c.UpdateProjectCustomerCenter(ctx, projectID, &UpdateProjectCustomerCenterParams{Locales: customerCenterLocales(locales)}, body)
}
