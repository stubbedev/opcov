<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('file_ai_provenance', function (Blueprint $table) {
            $table->unsignedBigInteger('file_id')->primary();
            $table->foreign('file_id')->references('id')->on('files');
        });
    }
};
