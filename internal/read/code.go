package read

// Code is every reader of code, one for each language Caliper reads. Each
// command that reads the map asks them all, and one that finds nothing in
// its language adds nothing.
var Code = []Reader{Go, Terraform, TypeScript}
