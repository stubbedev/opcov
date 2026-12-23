<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('files', function (Blueprint $table) {
            $table->foreignId('reviewer_id')->nullable()->change();
            $table->dropForeign(['group_id']);
            $table->renameColumn('uploader_client_id', 'owner_client_id');
        });
        DB::statement('ALTER TABLE files ADD CONSTRAINT files_batch_id_foreign FOREIGN KEY (batch_id) REFERENCES batches (id)');
    }
};
