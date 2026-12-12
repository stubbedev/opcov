<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('files', function (Blueprint $table) {
            $table->id();
            $table->unsignedBigInteger('client_id');
            $table->unsignedBigInteger('folder_id')->nullable();
            $table->string('name');
            $table->foreignId('owner_id')->constrained('owners')->cascadeOnDelete();
        });
        Schema::table('files', function (Blueprint $table) {
            $table->dropForeign('files_folder_id_foreign');
            $table->foreign('folder_id', 'files_folder_fk')->references('id')->on('folders')->nullOnDelete();
        });
    }
};
