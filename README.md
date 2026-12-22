[![codecov](https://codecov.io/gh/mini-maxit/backend/graph/badge.svg?token=AS7XEYOXBB)](https://codecov.io/gh/mini-maxit/backend)
# Development

## Run

To run the appication you need running **docker** with **docker compose**

You also need to have local image of file-storage build and stored. The tag for image should be `maxit/file-storage`. Refer to [documentation](https://github.com/mini-maxit/file-storage?tab=readme-ov-file#build) on how to do it.

```bash
docker compose up --build -d
```

## Migrations

[Atlas](https://atlasgo.io/getting-started#installation) is used for database migrations. You can find migration files in `migrations` folder.

To generate new migration file you can use the following command:

```bash
make migrate-diff name=<migration_name>
```

To apply migrations to database you can use:

```bash
make migrate-apply DATABASE_URL=<database_url>
```


## You might need it

### DUMP=true

If you set `DUMP=true` in the .env file, and start application using provided dev docker compose the app will start with some values present in database. For now this includes:

- Admin user. Email=`admin@admin.com` Password=`adminadmin`
- Teacher user. Email=`teacher@teacher.com` Password=`teacherteacher`
- Student user. Email=`student@student.com` Password=`studentstudent`

### Test data

To fill a development database with users, groups, tasks, contests and submissions, run this from the repository root:

```bash
go run ./cmd/generate-test-data -password 'Example1!'
```

It reads the same environment variables as the backend and also needs the file storage to be running. The database must be migrated, and the backend must have connected to a worker once, so that languages exist. Submissions are left pending, and a running backend sends them to the workers.

Use `-help` to see how to change the amounts, for example `-students 100 -teachers 5 -contests 10`. Tasks come from `cmd/generate-test-data/fixtures`: add `<name>.zip` and a solution such as `<name>.cpp` to get more. Do not run it against production.

### Swagger docs
In order to generate swagger documentation you need to have installed `swag` tool. You can install it using:

```bash
go install github.com/swaggo/swag/v2/cmd/swag@v2.0.0-rc6
```

Next you can generate swagger documentation using:

```bash
make docs
```

You can access it at `/api/v1/docs` when the application is running.

### Mocks
In order to generate mocks for services and repositories, you need to have the `mockgen` tool installed. You can install it using:

```bash
go install go.uber.org/mock/mockgen@latest
make mocks
```


# Endpoints

You can check automaticaly generated swagger documentation [here](https://mini-maxit.github.io/backend/). Documentation is generated from code comments, so please excuse if there are mistakes.
