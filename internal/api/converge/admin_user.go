package converge

// MongoDBRole is a MongoDB role and the database it is granted on.
type MongoDBRole struct {
	Role     string `json:"role"`
	Database string `json:"database"`
}

// MongoDBUser is the MongoDB admin user of a cluster that runs Converge for MongoDB.
type MongoDBUser struct {
	Name     string        `json:"name"`
	Database string        `json:"database"`
	Roles    []MongoDBRole `json:"roles"`

	// Password is only returned when the admin user is created or reset.
	Password *string `json:"password,omitempty"`
}
