package outcomes

import (
	"testing"
	"testing/fstest"
)

const (
	migrationHead = "<?php\nuse Illuminate\\Database\\Migrations\\Migration; use Illuminate\\Database\\Schema\\Blueprint; use Illuminate\\Support\\Facades\\DB; use Illuminate\\Support\\Facades\\Schema;\nreturn new class extends Migration { public function up(): void { "
	filesTable    = migrationHead + "Schema::create('files', function (Blueprint $table) { $table->unsignedBigInteger('client_id'); }); } };"
	errInteger    = "after %s: nullable %t, integer %t, want nullable %t, integer %t"
)

func TestAColumnIsAnIntegerOnlyWhenEveryMigrationThatNamesItIsRead(t *testing.T) {
	for _, c := range []struct {
		after, up         string
		nullable, integer bool
	}{
		{after: "raw SQL", up: "DB::statement('ALTER TABLE files MODIFY client_id VARCHAR(20) NULL'); } };"},
		{after: "raw SQL and another column", up: "DB::statement('ALTER TABLE files ADD size INT'); Schema::table('files', function (Blueprint $table) { $table->string('name'); }); } };"},
		{after: "a table name in a variable", up: "$t = 'files'; Schema::table($t, function (Blueprint $table) { $table->string('client_id')->change(); }); } };"},
		{after: "a table name from the configuration", up: "Schema::table(config('x.table'), fn (Blueprint $table) => $table->string('client_id')->change()); } };"},
		{after: "a syntax error", up: "Schema::table('files', function (Blueprint $table) { $table->string('client_id')->change(); }); syntax error here } };"},
		{after: "a column name in a variable", up: "Schema::table('files', function (Blueprint $table) { $c = 'client_id'; $table->string($c)->change(); }); } };"},
		{after: "a loop over column names", up: "Schema::table('files', function (Blueprint $table) { foreach (['client_id'] as $c) { $table->string($c)->change(); } }); } };"},
		{after: "a closure in a variable", up: "$cb = function (Blueprint $table) { $table->string('client_id')->change(); }; Schema::table('files', $cb); } };"},
		{after: "a helper method", up: "Schema::table('files', function (Blueprint $table) { $this->alter($table); }); } private function alter(Blueprint $table): void { $table->string('client_id')->change(); } };"},
		{after: "the schema builder of a connection", up: "app('db')->connection()->getSchemaBuilder()->table('files', function (Blueprint $table) { $table->string('client_id')->change(); }); } };"},
		{after: "the PDO connection", up: "Schema::getConnection()->getPdo()->exec('ALTER TABLE files MODIFY client_id VARCHAR(20)'); } };"},
		{after: "interpolated SQL", up: "$n = 20; Schema::getConnection()->getPdo()->exec(\"ALTER TABLE files MODIFY client_id VARCHAR($n)\"); } };"},
		{after: "a branch", up: "Schema::table('files', function (Blueprint $table) { if (config('x')) { $table->string('client_id')->change(); } else { $table->unsignedBigInteger('client_id')->change(); } }); } };"},
		{after: "a conditional alteration", up: "if (config('x')) { Schema::table('files', function (Blueprint $table) { $table->unsignedBigInteger('client_id')->change(); }); } } };"},
		{after: "a column definition in a variable", up: "Schema::table('files', function (Blueprint $table) { $column = $table->string('client_id'); $column->change(); }); } };"},
		{after: "a string column", up: "Schema::table('files', function (Blueprint $table) { $table->string('client_id')->change(); }); } };"},
		{after: "a dropped column", up: "Schema::table('files', function (Blueprint $table) { $table->dropColumn('client_id'); }); } };"},
		{after: "several dropped columns", up: "Schema::table('files', function (Blueprint $table) { $table->dropColumn('name', 'client_id'); }); } };"},
		{after: "a macro of the blueprint", up: "Schema::table('files', function (Blueprint $table) { $table->owned('client_id'); }); } };"},
		{after: "another table", up: "Schema::create('b', function (Blueprint $table) { $table->unsignedBigInteger('client_id'); }); } };", integer: true},
		{after: "another column", up: "Schema::table('files', function (Blueprint $table) { $table->string('old_client_id'); }); } };", integer: true},
		{after: "a nullable change", up: "Schema::table('files', function (Blueprint $table) { $table->unsignedBigInteger('client_id')->nullable()->change(); }); } };", nullable: true, integer: true},
		{after: "an undone string", up: "} public function down(): void { Schema::table('files', function (Blueprint $table) { $table->string('client_id')->change(); }); } };", integer: true},
	} {
		t.Run(c.after, func(t *testing.T) {
			read := migratedFrom(fstest.MapFS{
				"migrations/1_create.php": {Data: []byte(filesTable)},
				"migrations/2_alter.php":  {Data: []byte(migrationHead + c.up)},
			}, "migrations")
			if nullable, integer := read.integer("files", "client_id"); integer != c.integer || integer && nullable != c.nullable {
				t.Errorf(errInteger, c.after, nullable, integer, c.nullable, c.integer)
			}
		})
	}
}
