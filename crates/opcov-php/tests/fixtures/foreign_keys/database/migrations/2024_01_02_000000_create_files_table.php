<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('files')) {
            Schema::create('files', function (Blueprint $table) {
                $table->id();
                $table->foreignId('client_id')->constrained();
                $table->foreignId('folder_id')->nullable()->constrained();
                $table->unsignedBigInteger('owner_id');
                $table->foreignIdFor(App\Models\Team::class)->constrained();
                $table->foreignId('archive_id')->constrained();
                $table->unsignedBigInteger('batch_id');
                $table->foreignId('reviewer_id')->constrained('users');
                $table->foreignId('group_id')->constrained('clients');
                $table->foreignId('uploader_client_id')->constrained('clients')->cascadeOnDelete();
                $table->foreignId('category_id')->constrained();
                $table->foreignId('person_id')->constrained();
            });
        }
    }
};
