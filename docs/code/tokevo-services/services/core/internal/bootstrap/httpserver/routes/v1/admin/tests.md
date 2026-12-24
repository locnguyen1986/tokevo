# tokevo-services/services/core/internal/bootstrap/httpserver/routes/v1/admin: tests

## people_routes_test.go

### `TestPeopleAdministrationRoutesAreRegistered`

TestPeopleAdministrationRoutesAreRegistered pins the people-administration routes on the real AdminRoute after both halves were merged: the customer-app member disable / enable writes and the platform console's two filter reads. The handlers are nil — only the registered method + path tree is checked. The model and provider routes are zero values: their registration reads fields of the receiver, so a nil pointer would panic before any route is added.
