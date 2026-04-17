from dataclasses import dataclass

import structlog

logger = structlog.get_logger()


@dataclass
class RetrievedChunk:
    document_id: str
    chunk_index: int
    content: str
    score: float
    filename: str = ""


class Retriever:
    """Finds relevant document chunks for a query using pgvector + optional FTS."""

    def __init__(self, embedding_provider, db_pool):
        self.embedding = embedding_provider
        self.db = db_pool

    async def retrieve(
        self,
        query: str,
        limit: int = 5,
        workspace_id: str | None = None,
    ) -> list[RetrievedChunk]:
        """Retrieve relevant chunks for a query using cosine similarity."""
        if self.db is None:
            return []

        # Embed the query
        embeddings = await self.embedding.embed([query])
        if not embeddings:
            return []

        query_embedding = embeddings[0]

        # pgvector cosine similarity search
        async with self.db.acquire() as conn:
            sql = """
                SELECT dc.document_id, dc.chunk_index, dc.content,
                       1 - (dc.embedding <=> $1::vector) as score,
                       d.filename
                FROM document_chunks dc
                JOIN documents d ON d.id = dc.document_id::uuid
                WHERE d.status = 'ready'
            """
            args = [str(query_embedding)]

            if workspace_id:
                sql += " AND d.workspace_id = $2::uuid"
                args.append(workspace_id)

            sql += " ORDER BY dc.embedding <=> $1::vector LIMIT $" + str(len(args) + 1)
            args.append(limit)

            rows = await conn.fetch(sql, *args)

        return [
            RetrievedChunk(
                document_id=str(row["document_id"]),
                chunk_index=row["chunk_index"],
                content=row["content"],
                score=float(row["score"]),
                filename=row["filename"],
            )
            for row in rows
        ]
